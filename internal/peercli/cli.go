package peercli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// RunOptions configures IO streams, environment lookup, and optional dialer injection.
type RunOptions struct {
	Stdout    io.Writer
	Stderr    io.Writer
	LookupEnv func(string) (string, bool)
	Dial      func(ctx context.Context, creds Credentials) (*Client, error)
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(v string) error {
	trimmed := strings.TrimSpace(v)
	if trimmed != "" {
		*s = append(*s, trimmed)
	}
	return nil
}

type usageError struct {
	msg string
}

func (e *usageError) Error() string { return e.msg }

// Run executes a `skeind peer <subcommand>` invocation and returns the process exit code.
func Run(ctx context.Context, args []string, opts RunOptions) int {
	if ctx == nil {
		ctx = context.Background()
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	lookupEnv := opts.LookupEnv
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	dialFn := opts.Dial
	if dialFn == nil {
		dialFn = Dial
	}

	if len(args) == 0 {
		writeRootUsage(stdout)
		return 0
	}

	subcmd := strings.TrimSpace(args[0])
	subArgs := args[1:]
	switch subcmd {
	case "help", "-h", "--help", "-help":
		writeRootUsage(stdout)
		return 0
	}

	jsonOut := hasJSONFlag(subArgs)

	var (
		result any
		format func(io.Writer)
		err    error
	)

	switch subcmd {
	case "list":
		result, jsonOut, format, err = runList(ctx, subArgs, lookupEnv, dialFn)
	case "read":
		result, jsonOut, format, err = runRead(ctx, subArgs, lookupEnv, dialFn)
	case "diff":
		result, jsonOut, format, err = runDiff(ctx, subArgs, lookupEnv, dialFn)
	case "send":
		result, jsonOut, format, err = runSend(ctx, subArgs, lookupEnv, dialFn)
	case "messages":
		result, jsonOut, format, err = runMessages(ctx, subArgs, lookupEnv, dialFn)
	case "ask":
		result, jsonOut, format, err = runAsk(ctx, subArgs, lookupEnv, dialFn)
	case "wait":
		result, jsonOut, format, err = runWait(ctx, subArgs, lookupEnv, dialFn)
	case "watch":
		result, jsonOut, format, err = runWatch(ctx, subArgs, lookupEnv, dialFn)
	case "claim":
		result, jsonOut, format, err = runClaim(ctx, subArgs, lookupEnv, dialFn)
	case "harnesses":
		result, jsonOut, format, err = runHarnesses(ctx, subArgs, lookupEnv, dialFn)
	case "roles":
		result, jsonOut, format, err = runRoles(ctx, subArgs, lookupEnv, dialFn)
	case "spawn":
		result, jsonOut, format, err = runSpawn(ctx, subArgs, lookupEnv, dialFn)
	default:
		err = &usageError{msg: fmt.Sprintf("unknown peer subcommand %q (expected list|read|diff|send|messages|ask|wait|watch|claim|harnesses|roles|spawn)", subcmd)}
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeSubcommandUsage(stdout, subcmd)
			return 0
		}
		writeError(stderr, err, jsonOut)
		var uErr *usageError
		if errors.As(err, &uErr) {
			return 2
		}
		return 1
	}

	if jsonOut {
		if err := writeJSON(stdout, result); err != nil {
			writeError(stderr, err, true)
			return 1
		}
		return 0
	}
	if format != nil {
		format(stdout)
	}
	return 0
}

func connectClient(
	ctx context.Context,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (*Client, error) {
	creds, err := DiscoverCredentials(lookupEnv)
	if err != nil {
		return nil, err
	}
	return dialFn(ctx, creds)
}

func runList(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut     bool
		includeSelf bool
		projectID   string
	)
	fs := newFlagSet("list")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.BoolVar(&includeSelf, "include-self", false, "include caller session in peer list")
	fs.StringVar(&projectID, "project", "", "override target project ID")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 0 {
		return nil, jsonOut, nil, &usageError{msg: "list does not accept positional arguments"}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.List(ctx, protocol.PeerListParams{
		ProjectID:   strings.TrimSpace(projectID),
		IncludeSelf: includeSelf,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerList(w, res) }, nil
}

func runRead(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut  bool
		full     bool
		delta    bool
		afterSeq uint64
		tokenCap int
	)
	fs := newFlagSet("read")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.BoolVar(&full, "full", false, "request full digest")
	fs.BoolVar(&delta, "delta", false, "request delta digest")
	fs.Uint64Var(&afterSeq, "after-seq", 0, "fetch digest events after sequence number")
	fs.IntVar(&tokenCap, "token-cap", 0, "maximum token budget for digest")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return nil, jsonOut, nil, &usageError{msg: "usage: skeind peer read <session-id> [--full|--delta] [--after-seq N] [--token-cap N] [--json]"}
	}
	if full && delta {
		return nil, jsonOut, nil, &usageError{msg: "--full and --delta cannot be combined"}
	}
	if tokenCap < 0 {
		return nil, jsonOut, nil, &usageError{msg: "--token-cap must be >= 0"}
	}

	mode := ""
	if full {
		mode = "full"
	} else if delta {
		mode = "delta"
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Digest(ctx, protocol.PeerDigestParams{
		TargetSessionID: strings.TrimSpace(pos[0]),
		Mode:            mode,
		AfterSeq:        afterSeq,
		TokenCap:        tokenCap,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerDigest(w, res) }, nil
}

func runDiff(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut  bool
		maxBytes int
	)
	fs := newFlagSet("diff")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.IntVar(&maxBytes, "max-bytes", 0, "maximum patch byte size")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
		return nil, jsonOut, nil, &usageError{msg: "usage: skeind peer diff <session-id> [--max-bytes N] [--json]"}
	}
	if maxBytes < 0 {
		return nil, jsonOut, nil, &usageError{msg: "--max-bytes must be >= 0"}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Diff(ctx, protocol.PeerDiffParams{
		TargetSessionID: strings.TrimSpace(pos[0]),
		MaxBytes:        maxBytes,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerDiff(w, res) }, nil
}

const (
	sendUsage  = "usage: skeind peer send [<session-id> | --to <session-id>] \"<msg>\" [--wake] [--steer] [--kind info|question|answer|alert|handoff|claim] [--reply-to <id>] [--artifact <path>]... [--json]"
	askUsage   = "usage: skeind peer ask [<session-id> | --to <session-id>] \"<msg>\" [--timeout 60s] [--artifact <path>]... [--json]"
	waitUsage  = "usage: skeind peer wait [<session-id> | --to <session-id>] [--until idle|reply|waiting_approval|turn_completed|any] [--reply-to <id>] [--timeout 60s] [--json]"
	watchUsage = "usage: skeind peer watch [<session-id> | --to <session-id>] [--until idle|reply|waiting_approval|turn_completed|any] [--reply-to <id>] [--ttl 30m] [--note \"...\"] [--cancel] [--json]"
)

func runSend(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut   bool
		wake      bool
		steer     bool
		toSession string
		kindStr   string
		replyTo   string
		artifacts stringSliceFlag
	)
	fs := newFlagSet("send")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.BoolVar(&wake, "wake", false, "wake target peer session")
	fs.BoolVar(&steer, "steer", false, "steer active target turn if supported")
	fs.StringVar(&toSession, "to", "", "target peer session ID (alternative to positional <session-id>)")
	fs.StringVar(&kindStr, "kind", string(protocol.PeerMsgInfo), "message kind: info|question|answer|alert|handoff|claim")
	fs.StringVar(&replyTo, "reply-to", "", "message ID being replied to")
	fs.Var(&artifacts, "artifact", "attach artifact path (repeatable)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	targetSessionID, body, err := resolveTargetAndMessage(toSession, flagVisited(fs, "to"), pos, sendUsage)
	if err != nil {
		return nil, jsonOut, nil, err
	}

	kind := protocol.PeerMessageKind(strings.TrimSpace(kindStr))
	if kind == "" {
		kind = protocol.PeerMsgInfo
	}
	if !kind.Valid() || kind == protocol.PeerMsgSpawn {
		return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --kind %q (expected info|question|answer|alert|handoff|claim)", kindStr)}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Send(ctx, protocol.PeerSendParams{
		ToSessionID: targetSessionID,
		Kind:        kind,
		Body:        body,
		ReplyToID:   strings.TrimSpace(replyTo),
		Artifacts:   []string(artifacts),
		Wake:        wake,
		Steer:       steer,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerSend(w, res) }, nil
}

func runMessages(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut  bool
		unread   bool
		markRead bool
		limit    int
	)
	fs := newFlagSet("messages")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.BoolVar(&unread, "unread", false, "return only unread messages")
	fs.BoolVar(&markRead, "mark-read", false, "mark returned messages as read")
	fs.IntVar(&limit, "limit", 0, "maximum number of messages to return")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 0 {
		return nil, jsonOut, nil, &usageError{msg: "messages does not accept positional arguments"}
	}
	if limit < 0 {
		return nil, jsonOut, nil, &usageError{msg: "--limit must be >= 0"}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Messages(ctx, protocol.PeerMessagesParams{
		UnreadOnly: unread,
		MarkRead:   markRead,
		Limit:      limit,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerMessages(w, res) }, nil
}

func runAsk(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut    bool
		toSession  string
		timeoutStr string
		artifacts  stringSliceFlag
	)
	fs := newFlagSet("ask")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&toSession, "to", "", "target peer session ID (alternative to positional <session-id>)")
	fs.StringVar(&timeoutStr, "timeout", "60s", "wait timeout duration (e.g. 60s, 2m)")
	fs.Var(&artifacts, "artifact", "attach artifact path (repeatable)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	targetSessionID, body, err := resolveTargetAndMessage(toSession, flagVisited(fs, "to"), pos, askUsage)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	timeout, err := parsePositiveDuration("--timeout", timeoutStr)
	if err != nil {
		return nil, jsonOut, nil, err
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Ask(ctx, AskParams{
		TargetSessionID: targetSessionID,
		Body:            body,
		Artifacts:       []string(artifacts),
		Timeout:         timeout,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerAsk(w, res) }, nil
}

func runWait(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut    bool
		toSession  string
		until      string
		replyTo    string
		timeoutStr string
	)
	fs := newFlagSet("wait")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&toSession, "to", "", "target peer session ID (alias for positional <session-id>)")
	fs.StringVar(&until, "until", "", "condition: idle|reply|waiting_approval|turn_completed|any")
	fs.StringVar(&replyTo, "reply-to", "", "wait for reply to this message ID")
	fs.StringVar(&timeoutStr, "timeout", "60s", "wait timeout duration (e.g. 60s, 2m)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 1 {
		return nil, jsonOut, nil, &usageError{msg: waitUsage}
	}

	toSet := flagVisited(fs, "to")
	toSession = strings.TrimSpace(toSession)
	if toSet && toSession == "" {
		return nil, jsonOut, nil, &usageError{msg: "--to must not be empty"}
	}

	posSession := ""
	if len(pos) == 1 {
		posSession = strings.TrimSpace(pos[0])
		if posSession == "" {
			return nil, jsonOut, nil, &usageError{msg: waitUsage}
		}
	}

	targetSessionID := ""
	switch {
	case toSession != "" && posSession != "":
		if toSession != posSession {
			return nil, jsonOut, nil, &usageError{
				msg: fmt.Sprintf("conflicting target session IDs: --to %q does not match positional %q", toSession, posSession),
			}
		}
		targetSessionID = toSession
	case toSession != "":
		targetSessionID = toSession
	default:
		targetSessionID = posSession
	}

	replyTo = strings.TrimSpace(replyTo)
	if targetSessionID == "" && replyTo == "" {
		return nil, jsonOut, nil, &usageError{msg: waitUsage}
	}

	until = strings.ToLower(strings.TrimSpace(until))
	if until == "" {
		if replyTo != "" {
			until = "reply"
		} else {
			until = "idle"
		}
	}
	if !isValidWaitUntil(until) {
		return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --until %q (expected idle|reply|waiting_approval|turn_completed|any)", until)}
	}

	timeout, err := parsePositiveDuration("--timeout", timeoutStr)
	if err != nil {
		return nil, jsonOut, nil, err
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Wait(ctx, protocol.PeerWaitParams{
		TargetSessionID: targetSessionID,
		ReplyToID:       replyTo,
		Until:           until,
		TimeoutMS:       int(timeout.Milliseconds()),
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerWait(w, res) }, nil
}

func runWatch(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut   bool
		toSession string
		until     string
		replyTo   string
		ttlStr    string
		note      string
		cancel    bool
	)
	fs := newFlagSet("watch")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&toSession, "to", "", "target peer session ID (alias for positional <session-id>)")
	fs.StringVar(&until, "until", "", "condition: idle|reply|waiting_approval|turn_completed|any")
	fs.StringVar(&replyTo, "reply-to", "", "watch for reply to this message ID")
	fs.StringVar(&ttlStr, "ttl", "30m", "watch TTL duration before expiry (e.g. 30m, 1h)")
	fs.StringVar(&note, "note", "", "reminder note included in the wakeup prompt")
	fs.BoolVar(&cancel, "cancel", false, "cancel active watch(es) matching target/reply-to (or all caller watches)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 1 {
		return nil, jsonOut, nil, &usageError{msg: watchUsage}
	}

	toSet := flagVisited(fs, "to")
	toSession = strings.TrimSpace(toSession)
	if toSet && toSession == "" {
		return nil, jsonOut, nil, &usageError{msg: "--to must not be empty"}
	}
	posSession := ""
	if len(pos) == 1 {
		posSession = strings.TrimSpace(pos[0])
		if posSession == "" {
			return nil, jsonOut, nil, &usageError{msg: watchUsage}
		}
	}

	targetSessionID := ""
	switch {
	case toSession != "" && posSession != "":
		if toSession != posSession {
			return nil, jsonOut, nil, &usageError{
				msg: fmt.Sprintf("conflicting target session IDs: --to %q does not match positional %q", toSession, posSession),
			}
		}
		targetSessionID = toSession
	case toSession != "":
		targetSessionID = toSession
	default:
		targetSessionID = posSession
	}

	replyTo = strings.TrimSpace(replyTo)
	if !cancel && targetSessionID == "" && replyTo == "" {
		return nil, jsonOut, nil, &usageError{msg: watchUsage}
	}

	until = strings.ToLower(strings.TrimSpace(until))
	if !cancel {
		if until == "" {
			if replyTo != "" {
				until = "reply"
			} else {
				until = "idle"
			}
		}
		if !isValidWaitUntil(until) {
			return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --until %q (expected idle|reply|waiting_approval|turn_completed|any)", until)}
		}
	}

	var timeoutMS int
	if !cancel {
		ttl, err := parsePositiveDuration("--ttl", ttlStr)
		if err != nil {
			return nil, jsonOut, nil, err
		}
		timeoutMS = int(ttl.Milliseconds())
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Watch(ctx, protocol.PeerWatchParams{
		TargetSessionID: targetSessionID,
		ReplyToID:       replyTo,
		Until:           until,
		TimeoutMS:       timeoutMS,
		Note:            strings.TrimSpace(note),
		Cancel:          cancel,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerWatch(w, res) }, nil
}

func runClaim(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut bool
		note    string
		release bool
	)
	fs := newFlagSet("claim")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&note, "note", "", "advisory note explaining the file claim")
	fs.BoolVar(&release, "release", false, "release matching claims (or all session claims if no paths given)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	paths := make([]string, 0, len(pos))
	for _, p := range pos {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			paths = append(paths, trimmed)
		}
	}
	if !release && len(paths) == 0 {
		return nil, jsonOut, nil, &usageError{msg: "usage: skeind peer claim <path...> [--note \"...\"] [--release] [--json]"}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Claim(ctx, protocol.PeerClaimParams{
		Paths:   paths,
		Note:    strings.TrimSpace(note),
		Release: release,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerClaim(w, res, release) }, nil
}

func runHarnesses(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut    bool
		harnessStr string
		refresh    bool
		projectID  string
	)
	fs := newFlagSet("harnesses")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&harnessStr, "harness", "", "filter to harness: codex|omp|opencode|agy|droid")
	fs.BoolVar(&refresh, "refresh", false, "force live model catalog refresh")
	fs.StringVar(&projectID, "project", "", "override target project ID")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 0 {
		return nil, jsonOut, nil, &usageError{msg: "harnesses does not accept positional arguments"}
	}

	var harness protocol.HarnessKind
	if trimmed := strings.ToLower(strings.TrimSpace(harnessStr)); trimmed != "" {
		harness = protocol.HarnessKind(trimmed)
		if !isPeerAgentHarness(harness) {
			return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --harness %q (expected codex|omp|opencode|agy|droid)", harnessStr)}
		}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Harnesses(ctx, protocol.PeerHarnessesParams{
		ProjectID: strings.TrimSpace(projectID),
		Harness:   harness,
		Refresh:   refresh,
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerHarnesses(w, res) }, nil
}

func runRoles(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut   bool
		projectID string
	)
	fs := newFlagSet("roles")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&projectID, "project", "", "override target project ID")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 0 {
		return nil, jsonOut, nil, &usageError{msg: "roles does not accept positional arguments"}
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	res, err := client.Roles(ctx, protocol.PeerRolesParams{
		ProjectID: strings.TrimSpace(projectID),
	})
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerRoles(w, res) }, nil
}

func runSpawn(
	ctx context.Context,
	args []string,
	lookupEnv func(string) (string, bool),
	dialFn func(context.Context, Credentials) (*Client, error),
) (any, bool, func(io.Writer), error) {
	var (
		jsonOut         bool
		roleStr         string
		harnessStr      string
		model           string
		effort          string
		reasoningEffort string
		prompt          string
		title           string
		ephemeral       bool
		keepOpen        bool
		createWorktree  bool
		worktreeID      string
		branch          string
		baseBranch      string
		accessModeStr   string
		artifacts       stringSliceFlag
		waitAfter       bool
		noNotify        bool
		until           string
		timeoutStr      string
	)
	fs := newFlagSet("spawn")
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON")
	fs.StringVar(&roleStr, "role", "", "configured model role (e.g. fast|review|plan or custom)")
	fs.StringVar(&harnessStr, "harness", "", "target harness (optional when --role is set): codex|omp|opencode|agy|droid")
	fs.StringVar(&model, "model", "", "model ID to bind to the spawned session")
	fs.StringVar(&effort, "effort", "", "reasoning effort tier (e.g. low|medium|high|xhigh)")
	fs.StringVar(&reasoningEffort, "reasoning-effort", "", "alias for --effort")
	fs.StringVar(&prompt, "prompt", "", "initial task prompt for the spawned session")
	fs.StringVar(&title, "title", "", "optional session title")
	fs.BoolVar(&ephemeral, "ephemeral", false, "run as ephemeral subagent (default when spawning from a parent session; hidden from sidebar, auto-sleeps on completion)")
	fs.BoolVar(&keepOpen, "keep-open", false, "opt into a persistent, visible standalone child session in the sidebar (ephemeral=false)")
	fs.BoolVar(&createWorktree, "worktree", false, "create an isolated Git worktree for the spawned session")
	fs.StringVar(&worktreeID, "worktree-id", "", "bind the spawned session to an existing worktree ID")
	fs.StringVar(&branch, "branch", "", "branch name for a newly created worktree (implies --worktree)")
	fs.StringVar(&baseBranch, "base", "", "base ref for a newly created worktree (implies --worktree)")
	fs.StringVar(&accessModeStr, "access-mode", "", "access mode: plan|ask|auto_edit|full_auto")
	fs.Var(&artifacts, "artifact", "attach artifact path (repeatable)")
	fs.BoolVar(&waitAfter, "wait", false, "wait for the spawned child session to reach --until")
	fs.BoolVar(&noNotify, "no-notify", false, "do not auto-wake/notify parent session when async spawn completes")
	fs.StringVar(&until, "until", "", "wait condition when --wait is set: idle|reply|waiting_approval|turn_completed|any (default idle)")
	fs.StringVar(&timeoutStr, "timeout", "120s", "timeout duration for spawn RPC (and wait when --wait is set)")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return nil, jsonOut, nil, wrapFlagErr(err)
	}
	if len(pos) > 1 {
		return nil, jsonOut, nil, &usageError{msg: "spawn accepts at most one positional prompt argument"}
	}

	role := protocol.NormalizeRoleName(roleStr)
	if flagVisited(fs, "role") || role != "" {
		if err := protocol.ValidateRoleName(roleStr); err != nil {
			msg := err.Error()
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr.Message != "" {
				msg = rpcErr.Message
			}
			return nil, jsonOut, nil, &usageError{msg: msg}
		}
	}

	harness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(harnessStr)))
	if flagVisited(fs, "harness") && harness == "" {
		return nil, jsonOut, nil, &usageError{msg: "--harness must not be empty (expected codex|omp|opencode|agy|droid)"}
	}
	if harness != "" && !isPeerAgentHarness(harness) {
		return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --harness %q (expected codex|omp|opencode|agy|droid)", harnessStr)}
	}
	if role == "" && harness == "" {
		return nil, jsonOut, nil, &usageError{msg: "either --role or --harness is required"}
	}

	ephemeralSet := flagVisited(fs, "ephemeral")
	keepOpenSet := flagVisited(fs, "keep-open")
	if ephemeralSet && keepOpenSet {
		return nil, jsonOut, nil, &usageError{msg: "--ephemeral and --keep-open cannot be combined"}
	}
	var ephemeralPtr *bool
	if ephemeralSet {
		v := ephemeral
		ephemeralPtr = &v
	} else if keepOpenSet {
		v := !keepOpen
		ephemeralPtr = &v
	}

	effort = strings.TrimSpace(effort)
	reasoningEffort = strings.TrimSpace(reasoningEffort)
	if effort != "" && reasoningEffort != "" && effort != reasoningEffort {
		return nil, jsonOut, nil, &usageError{msg: "--effort and --reasoning-effort cannot both be set to different values"}
	}
	if effort == "" {
		effort = reasoningEffort
	}

	if len(pos) == 1 {
		if strings.TrimSpace(prompt) != "" && strings.TrimSpace(pos[0]) != "" {
			return nil, jsonOut, nil, &usageError{msg: "cannot specify both --prompt and a positional prompt argument"}
		}
		if strings.TrimSpace(prompt) == "" {
			prompt = pos[0]
		}
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = ""
	}

	worktreeID = strings.TrimSpace(worktreeID)
	branch = strings.TrimSpace(branch)
	baseBranch = strings.TrimSpace(baseBranch)
	if createWorktree && worktreeID != "" {
		return nil, jsonOut, nil, &usageError{msg: "--worktree and --worktree-id are mutually exclusive"}
	}
	if worktreeID != "" && (branch != "" || baseBranch != "") {
		return nil, jsonOut, nil, &usageError{msg: "--branch and --base cannot be combined with --worktree-id"}
	}
	if branch != "" || baseBranch != "" {
		createWorktree = true
	}

	var accessMode protocol.AccessMode
	if trimmedMode := strings.ToLower(strings.TrimSpace(accessModeStr)); trimmedMode != "" {
		accessMode = protocol.AccessMode(trimmedMode)
		if !isValidAccessMode(accessMode) {
			return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --access-mode %q (expected plan|ask|auto_edit|full_auto)", accessModeStr)}
		}
	}

	until = strings.ToLower(strings.TrimSpace(until))
	if until != "" {
		if !isValidWaitUntil(until) {
			return nil, jsonOut, nil, &usageError{msg: fmt.Sprintf("invalid --until %q (expected idle|reply|waiting_approval|turn_completed|any)", until)}
		}
	} else if waitAfter {
		until = "idle"
	}

	timeout, err := parsePositiveDuration("--timeout", timeoutStr)
	if err != nil {
		return nil, jsonOut, nil, err
	}

	client, err := connectClient(ctx, lookupEnv, dialFn)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	defer func() { _ = client.Close() }()

	notifyParent := !waitAfter && !noNotify
	params := protocol.PeerSpawnParams{
		Role:            role,
		Harness:         harness,
		Model:           strings.TrimSpace(model),
		ReasoningEffort: effort,
		Title:           strings.TrimSpace(title),
		Prompt:          prompt,
		Artifacts:       []string(artifacts),
		WorktreeID:      worktreeID,
		CreateWorktree:  createWorktree,
		WorktreeBranch:  branch,
		BaseBranch:      baseBranch,
		AccessMode:      accessMode,
		Ephemeral:       ephemeralPtr,
		NotifyParent:    &notifyParent,
	}

	if waitAfter {
		res, err := client.SpawnAndWait(ctx, params, timeout, timeout, until)
		if err != nil {
			return nil, jsonOut, nil, err
		}
		return res, jsonOut, func(w io.Writer) { formatPeerSpawnAndWait(w, res) }, nil
	}

	res, err := client.Spawn(ctx, params, timeout)
	if err != nil {
		return nil, jsonOut, nil, err
	}
	return res, jsonOut, func(w io.Writer) { formatPeerSpawn(w, res) }, nil
}

// --- Flag & Error Helpers ---

func flagVisited(fs *flag.FlagSet, name string) bool {
	visited := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			visited = true
		}
	})
	return visited
}

func resolveTargetAndMessage(toFlag string, toSet bool, pos []string, usage string) (string, string, error) {
	if toSet {
		target := strings.TrimSpace(toFlag)
		if target == "" {
			return "", "", &usageError{msg: "--to must not be empty"}
		}
		if len(pos) == 1 {
			if strings.TrimSpace(pos[0]) == "" {
				return "", "", &usageError{msg: usage}
			}
			return target, pos[0], nil
		}
		if len(pos) == 2 {
			return "", "", &usageError{
				msg: "cannot combine --to with positional <session-id>: pass either '<session-id> \"<msg>\"' or '--to <session-id> \"<msg>\"'",
			}
		}
		return "", "", &usageError{msg: usage}
	}
	if len(pos) != 2 || strings.TrimSpace(pos[0]) == "" || strings.TrimSpace(pos[1]) == "" {
		return "", "", &usageError{msg: usage}
	}
	return strings.TrimSpace(pos[0]), pos[1], nil
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("skeind peer "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func isPeerAgentHarness(h protocol.HarnessKind) bool {
	switch h {
	case protocol.HarnessCodex, protocol.HarnessOMP, protocol.HarnessOpenCode, protocol.HarnessAntigravity, protocol.HarnessDroid:
		return true
	default:
		return false
	}
}

func isValidAccessMode(m protocol.AccessMode) bool {
	switch m {
	case protocol.AccessPlan, protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto:
		return true
	default:
		return false
	}
}

func isValidWaitUntil(until string) bool {
	switch until {
	case "idle", "reply", "waiting_approval", "turn_completed", "any":
		return true
	default:
		return false
	}
}

func parseInterspersedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	isBool := make(map[string]bool)
	known := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) {
		known[f.Name] = true
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			isBool[f.Name] = true
		}
	})

	var flagArgs []string
	var positionals []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" || arg == "-help" {
			return nil, flag.ErrHelp
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			trimmed := strings.TrimLeft(arg, "-")
			name, _, hasEq := strings.Cut(trimmed, "=")
			flagArgs = append(flagArgs, arg)
			if known[name] && !hasEq && !isBool[name] {
				if i+1 < len(args) {
					i++
					flagArgs = append(flagArgs, args[i])
				}
			}
			continue
		}
		positionals = append(positionals, arg)
	}

	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	return positionals, nil
}

func hasJSONFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "-json" || arg == "--json=true" || arg == "-json=true" {
			return true
		}
	}
	return false
}

func parsePositiveDuration(flagName, raw string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || d <= 0 {
		return 0, &usageError{msg: fmt.Sprintf("invalid %s %q: must be a positive duration (e.g. 60s)", flagName, raw)}
	}
	return d, nil
}

func wrapFlagErr(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	return &usageError{msg: err.Error()}
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

func writeError(w io.Writer, err error, jsonOut bool) {
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		var uErr *usageError
		if errors.As(err, &uErr) {
			rpcErr = protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil)
		} else {
			rpcErr = protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, err.Error(), nil)
		}
	}

	if jsonOut {
		_ = writeJSON(w, rpcErr)
		return
	}
	if rpcErr.ErrorCode != "" {
		_, _ = fmt.Fprintf(w, "error [%s]: %s\n", rpcErr.ErrorCode, rpcErr.Message)
		return
	}
	_, _ = fmt.Fprintf(w, "error: %s\n", rpcErr.Message)
}

// --- Compact Human & Agent-Friendly Formatters ---

func writeRootUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage: skeind peer <subcommand> [args] [flags]

Subcommands:
  list                                  List sibling sessions, overlaps, and claims
  read <session-id>                     Read a token-budgeted digest of a peer session
  diff <session-id>                     Read a peer session's working-tree unified diff
  send [--to] <session-id> "<msg>"      Send a peer message (optionally --wake/--steer)
  messages                              Read peer mailbox messages
  ask [--to] <session-id> "<msg>"       Send a question with --wake and wait for a reply
  wait [--to] <session-id>              Wait synchronously for a peer state transition or reply
  watch [--to] <session-id>             Arm a one-shot async trigger to wake this session when peer finishes/replies
  claim <path...>                       Declare or release advisory file/glob claims
  harnesses                             List available harnesses, models, and effort tiers
  roles                                 List configured model roles and routing hints
  spawn [--role|--harness] [flags]      Spawn a managed subagent (ephemeral by default; --keep-open for visible child)

Use --json on any subcommand for machine-readable output.`)
}

func writeSubcommandUsage(w io.Writer, subcmd string) {
	switch subcmd {
	case "list":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer list [--include-self] [--project <id>] [--json]")
	case "read":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer read <session-id> [--full|--delta] [--after-seq N] [--token-cap N] [--json]")
	case "diff":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer diff <session-id> [--max-bytes N] [--json]")
	case "send":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer send [<session-id> | --to <session-id>] \"<msg>\" [--wake] [--steer] [--kind info|question|answer|alert|handoff|claim] [--reply-to <id>] [--artifact <path>]... [--json]")
	case "messages":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer messages [--unread] [--mark-read] [--limit N] [--json]")
	case "ask":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer ask [<session-id> | --to <session-id>] \"<msg>\" [--timeout 60s] [--artifact <path>]... [--json]")
	case "wait":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer wait [<session-id> | --to <session-id>] [--until idle|reply|waiting_approval|turn_completed|any] [--reply-to <id>] [--timeout 60s] [--json]")
	case "watch":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer watch [<session-id> | --to <session-id>] [--until idle|reply|waiting_approval|turn_completed|any] [--reply-to <id>] [--ttl 30m] [--note \"...\"] [--cancel] [--json]")
	case "claim":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer claim <path...> [--note \"...\"] [--release] [--json]")
	case "harnesses":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer harnesses [--harness codex|omp|opencode|agy|droid] [--refresh] [--project <id>] [--json]")
	case "roles":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer roles [--project <id>] [--json]")
	case "spawn":
		_, _ = fmt.Fprintln(w, "Usage: skeind peer spawn [--role <name>] [--harness <kind>] [--model <id>] [--effort <level>] [--prompt \"<text>\" | \"<text>\"] [--title <text>] [--ephemeral | --keep-open] [--worktree [--branch <name>] [--base <ref>] | --worktree-id <id>] [--access-mode plan|ask|auto_edit|full_auto] [--artifact <path>]... [--wait [--until idle|reply|waiting_approval|turn_completed|any]] [--no-notify] [--timeout 120s] [--json]")
	default:
		writeRootUsage(w)
	}
}

func formatPeerList(w io.Writer, res protocol.PeerListResult) {
	_, _ = fmt.Fprintf(w, "peers (%d) project=%s policy=%s ambient=%s\n",
		len(res.Peers), fallbackDash(res.ProjectID), fallbackDash(string(res.Policy.Policy)), fallbackDash(string(res.Policy.Ambient)))
	for _, p := range res.Peers {
		statusBadge := fallbackDash(string(p.Status))
		if !p.Status.IsWorking() {
			statusBadge += ", read-only"
		}
		line := fmt.Sprintf("- %s [%s] %s branch=%s seq=%d",
			p.SessionID, statusBadge, fallbackDash(string(p.Harness)), fallbackDash(p.Branch), p.LastSeq)
		if p.Title != "" {
			line += fmt.Sprintf(" title=%q", p.Title)
		}
		if len(p.TouchedFiles) > 0 {
			line += fmt.Sprintf(" files=%d", len(p.TouchedFiles))
		}
		if p.ActiveTool != "" {
			line += fmt.Sprintf(" tool=%s", p.ActiveTool)
		}
		if p.CurrentIntent != "" {
			line += fmt.Sprintf(" intent=%q", p.CurrentIntent)
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if len(res.Overlaps) > 0 {
		_, _ = fmt.Fprintf(w, "overlaps (%d):\n", len(res.Overlaps))
		for _, o := range res.Overlaps {
			_, _ = fmt.Fprintf(w, "- %s sessions=[%s] same_worktree=%v\n",
				o.FilePath, strings.Join(o.SessionIDs, ","), o.SameWorktree)
		}
	}
	if len(res.Claims) > 0 {
		_, _ = fmt.Fprintf(w, "claims (%d):\n", len(res.Claims))
		for _, c := range res.Claims {
			line := fmt.Sprintf("- %s by %s", c.PathGlob, c.SessionID)
			if c.Note != "" {
				line += fmt.Sprintf(" (%s)", c.Note)
			}
			_, _ = fmt.Fprintln(w, line)
		}
	}
}

func formatPeerDigest(w io.Writer, res protocol.PeerDigestResult) {
	_, _ = fmt.Fprintf(w, "session %s [%s] %s branch=%s mode=%s seq=%d..%d (~%d tokens)\n",
		res.SessionID, fallbackDash(string(res.Status)), fallbackDash(string(res.Harness)),
		fallbackDash(res.Branch), fallbackDash(res.Mode), res.FromSeq, res.ToSeq, res.EstimatedTokens)
	if strings.TrimSpace(res.DigestText) != "" {
		_, _ = fmt.Fprintln(w, strings.TrimRight(res.DigestText, "\n"))
		return
	}
	if res.Summary != "" {
		_, _ = fmt.Fprintf(w, "summary: %s\n", res.Summary)
	}
	if len(res.TouchedFiles) > 0 {
		_, _ = fmt.Fprintf(w, "files: %s\n", strings.Join(res.TouchedFiles, ", "))
	}
	for _, step := range res.PlanSteps {
		_, _ = fmt.Fprintf(w, "- [%s] %s\n", step.Status, step.Title)
	}
}

func formatPeerDiff(w io.Writer, res protocol.PeerDiffResult) {
	trunc := ""
	if res.Truncated {
		trunc = " [truncated]"
	}
	_, _ = fmt.Fprintf(w, "diff %s branch=%s (+%d -%d, %d files)%s\n",
		res.SessionID, fallbackDash(res.Branch), res.TotalAdditions, res.TotalDeletions, len(res.Files), trunc)
	if strings.TrimSpace(res.Patch) != "" {
		_, _ = fmt.Fprintln(w, strings.TrimRight(res.Patch, "\n"))
		return
	}
	if len(res.Files) == 0 {
		_, _ = fmt.Fprintln(w, "(no changes)")
		return
	}
	for _, f := range res.Files {
		_, _ = fmt.Fprintf(w, "- %s %s (+%d -%d)\n", f.Status, f.Path, f.Additions, f.Deletions)
	}
}

func formatPeerSend(w io.Writer, res protocol.PeerSendResult) {
	to := res.Message.ToSessionID
	if to == "" {
		to = "project"
	}
	var tags []string
	if res.Woke {
		tags = append(tags, "woke")
	}
	if res.Queued {
		tags = append(tags, "queued")
	}
	if res.Steered {
		tags = append(tags, "steered")
	}
	if res.ApprovalID != "" {
		tags = append(tags, "approval="+res.ApprovalID)
	}
	suffix := ""
	if len(tags) > 0 {
		suffix = " [" + strings.Join(tags, ",") + "]"
	}
	_, _ = fmt.Fprintf(w, "sent %s to %s kind=%s%s\n", res.Message.ID, to, res.Message.Kind, suffix)
}

func formatPeerMessages(w io.Writer, res protocol.PeerMessagesResult) {
	_, _ = fmt.Fprintf(w, "messages (%d, unread=%d)\n", len(res.Messages), res.UnreadCount)
	for _, m := range res.Messages {
		state := "unread"
		if m.ReadAt != nil {
			state = "read"
		}
		header := fmt.Sprintf("- %s [%s/%s] from=%s", m.ID, m.Kind, state, m.FromSessionID)
		if m.ReplyToID != "" {
			header += " reply_to=" + m.ReplyToID
		}
		_, _ = fmt.Fprintf(w, "%s: %s\n", header, m.Body)
		if len(m.Artifacts) > 0 {
			_, _ = fmt.Fprintf(w, "  artifacts: %s\n", strings.Join(m.Artifacts, ", "))
		}
	}
}

func formatPeerAsk(w io.Writer, res AskResult) {
	if res.Wait.Reply != nil {
		_, _ = fmt.Fprintf(w, "reply %s (to %s) from %s: %s\n",
			res.Wait.Reply.ID, res.Sent.Message.ID, res.Wait.Reply.FromSessionID, res.Wait.Reply.Body)
		return
	}
	if res.Wait.TimedOut {
		_, _ = fmt.Fprintf(w, "timed out waiting for reply to %s (reason=%s)\n",
			res.Sent.Message.ID, fallbackDash(res.Wait.Reason))
		return
	}
	_, _ = fmt.Fprintf(w, "ask %s finished (matched=%v reason=%s)\n",
		res.Sent.Message.ID, res.Wait.Matched, fallbackDash(res.Wait.Reason))
}

func formatPeerWait(w io.Writer, res protocol.PeerWaitResult) {
	var harness protocol.HarnessKind
	if res.Presence != nil {
		harness = res.Presence.Harness
	}
	formatPeerWaitWithHarness(w, res, harness)
}

func formatPeerWaitWithHarness(w io.Writer, res protocol.PeerWaitResult, harness protocol.HarnessKind) {
	if harness == "" && res.Presence != nil {
		harness = res.Presence.Harness
	}
	switch {
	case res.Reply != nil:
		_, _ = fmt.Fprintf(w, "matched reply %s from %s: %s\n",
			res.Reply.ID, res.Reply.FromSessionID, res.Reply.Body)
	case res.TimedOut:
		line := fmt.Sprintf("timed out (reason=%s)", fallbackDash(res.Reason))
		if res.Presence != nil {
			line += fmt.Sprintf(" session=%s status=%s seq=%d",
				res.Presence.SessionID, res.Presence.Status, res.Presence.LastSeq)
		}
		_, _ = fmt.Fprintln(w, line)
	default:
		line := fmt.Sprintf("wait matched=%v reason=%s", res.Matched, fallbackDash(res.Reason))
		if res.Presence != nil {
			line += fmt.Sprintf(" session=%s status=%s seq=%d",
				res.Presence.SessionID, res.Presence.Status, res.Presence.LastSeq)
		}
		_, _ = fmt.Fprintln(w, line)
	}

	if summary := formatPeerWaitSummary(res, harness); summary != "" {
		_, _ = fmt.Fprintf(w, "summary: %s\n", summary)
	}

	if trimmed := strings.TrimSpace(res.FinalReply); trimmed != "" {
		if res.Reply == nil || strings.TrimSpace(res.Reply.Body) != trimmed {
			_, _ = fmt.Fprintf(w, "final_reply:\n%s\n", strings.TrimRight(res.FinalReply, "\r\n"))
		}
	}
}

func formatPeerWaitSummary(res protocol.PeerWaitResult, harness protocol.HarnessKind) string {
	var parts []string
	if dur := formatDurationMs(res.DurationMs); dur != "" {
		parts = append(parts, dur)
	}
	if ttft := formatDurationMs(res.TTFTMs); ttft != "" {
		parts = append(parts, "ttft="+ttft)
	}
	if speed := formatThroughputTPS(res.TokensPerSec); speed != "" {
		parts = append(parts, speed)
	}
	if res.Usage != nil {
		if total := protocol.EffectiveTotalTokens(harness, *res.Usage); total > 0 {
			parts = append(parts, fmt.Sprintf("%d tok", total))
		}
		if cost := formatCostUSD(res.Usage.CostUSD, res.Usage.CostSource); cost != "" {
			parts = append(parts, cost)
		}
	}
	if len(res.ChangedFiles) > 0 {
		files := make([]string, 0, len(res.ChangedFiles))
		for _, f := range res.ChangedFiles {
			if trimmed := strings.TrimSpace(f); trimmed != "" {
				files = append(files, trimmed)
			}
		}
		if len(files) > 0 {
			parts = append(parts, "files: "+strings.Join(files, ", "))
		}
	}
	return strings.Join(parts, " | ")
}

func formatDurationMs(ms int64) string {
	if ms <= 0 {
		return ""
	}
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	if ms < 10_000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	}
	totalSec := int(math.Round(float64(ms) / 1000.0))
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	return fmt.Sprintf("%dm%ds", totalSec/60, totalSec%60)
}

func formatThroughputTPS(tps float64) string {
	if math.IsNaN(tps) || math.IsInf(tps, 0) || tps <= 0 {
		return ""
	}
	if tps >= 99.95 {
		return fmt.Sprintf("%.0f tok/s", tps)
	}
	if tps < 0.1 {
		tps = 0.1
	}
	return fmt.Sprintf("%.1f tok/s", tps)
}

func formatCostUSD(usd float64, costSource string) string {
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd <= 0 {
		return ""
	}
	prefix := ""
	if strings.EqualFold(strings.TrimSpace(costSource), protocol.UsageCostSourceEstimated) {
		prefix = "~"
	}
	if usd < 0.01 {
		return fmt.Sprintf("%s$%.4f", prefix, usd)
	}
	return fmt.Sprintf("%s$%.2f", prefix, usd)
}

func formatPeerWatch(w io.Writer, res protocol.PeerWatchResult) {
	if res.Cancelled {
		_, _ = fmt.Fprintf(w, "watch cancelled (count=%d)\n", res.CancelledCount)
		return
	}
	if res.AlreadyMatched {
		_, _ = fmt.Fprintf(w, "watch already matched target=%s until=%s\n", fallbackDash(res.TargetSessionID), fallbackDash(res.Until))
		if res.Wait != nil {
			formatPeerWait(w, *res.Wait)
		}
		return
	}
	line := fmt.Sprintf("watching %s id=%s until=%s", fallbackDash(res.TargetSessionID), fallbackDash(res.WatchID), fallbackDash(res.Until))
	if res.ReplyToID != "" {
		line += fmt.Sprintf(" reply_to=%s", res.ReplyToID)
	}
	if res.ExpiresAt != nil && !res.ExpiresAt.IsZero() {
		line += fmt.Sprintf(" expires_at=%s", res.ExpiresAt.UTC().Format(time.RFC3339))
	}
	_, _ = fmt.Fprintln(w, line)
}

func formatPeerClaim(w io.Writer, res protocol.PeerClaimResult, released bool) {
	verb := "claimed"
	if released {
		verb = "released"
	}
	_, _ = fmt.Fprintf(w, "%s (active claims=%d, overlaps=%d)\n", verb, len(res.Claims), len(res.Overlaps))
	for _, c := range res.Claims {
		line := fmt.Sprintf("- %s by %s", c.PathGlob, c.SessionID)
		if c.Note != "" {
			line += fmt.Sprintf(" (%s)", c.Note)
		}
		_, _ = fmt.Fprintln(w, line)
	}
	for _, o := range res.Overlaps {
		_, _ = fmt.Fprintf(w, "! overlap %s sessions=[%s] same_worktree=%v\n",
			o.FilePath, strings.Join(o.SessionIDs, ","), o.SameWorktree)
	}
}

func formatPeerHarnesses(w io.Writer, res protocol.PeerHarnessesResult) {
	if len(res.Harnesses) == 0 {
		_, _ = fmt.Fprintln(w, "harnesses (0)")
		return
	}
	for _, h := range res.Harnesses {
		avail := "unavailable"
		if h.Available {
			avail = "available"
		}
		meta := avail
		if status := strings.TrimSpace(h.CatalogStatus); status != "" {
			meta += ", " + status
		}
		errSuffix := ""
		if catErr := strings.TrimSpace(h.CatalogError); catErr != "" {
			errSuffix = fmt.Sprintf(" error=%q", catErr)
		}
		if len(h.Models) == 0 {
			_, _ = fmt.Fprintf(w, "%s (%s): (no models)%s\n", fallbackDash(string(h.Kind)), meta, errSuffix)
			continue
		}
		if len(h.Models) == 1 {
			_, _ = fmt.Fprintf(w, "%s (%s): %s%s\n", fallbackDash(string(h.Kind)), meta, formatModelInfo(h.Models[0]), errSuffix)
			continue
		}
		_, _ = fmt.Fprintf(w, "%s (%s):%s\n", fallbackDash(string(h.Kind)), meta, errSuffix)
		for _, m := range h.Models {
			_, _ = fmt.Fprintf(w, "  - %s\n", formatModelInfo(m))
		}
	}
}

func formatModelInfo(m protocol.ModelInfo) string {
	var b strings.Builder
	b.WriteString(fallbackDash(m.ID))
	if m.Default {
		b.WriteString(" (default)")
	}
	efforts := make([]string, 0, len(m.Efforts))
	for _, e := range m.Efforts {
		if trimmed := strings.TrimSpace(e); trimmed != "" {
			efforts = append(efforts, trimmed)
		}
	}
	defEffort := strings.TrimSpace(m.ReasoningEffort)
	switch {
	case len(efforts) > 0 && defEffort != "":
		fmt.Fprintf(&b, " [efforts: %s default=%s]", strings.Join(efforts, ","), defEffort)
	case len(efforts) > 0:
		fmt.Fprintf(&b, " [efforts: %s]", strings.Join(efforts, ","))
	case defEffort != "":
		fmt.Fprintf(&b, " [default=%s]", defEffort)
	}
	return b.String()
}

func formatPeerRoles(w io.Writer, res protocol.PeerRolesResult) {
	if len(res.Roles) == 0 {
		_, _ = fmt.Fprintln(w, "roles (0)")
		return
	}
	_, _ = fmt.Fprintf(w, "roles (%d)\n", len(res.Roles))
	for _, r := range res.Roles {
		var stateTags []string
		switch {
		case r.Available:
			stateTags = append(stateTags, "available")
		case !r.Configured && r.Target.IsEmpty() && r.EffectiveTarget.IsEmpty():
			stateTags = append(stateTags, "unconfigured")
		default:
			stateTags = append(stateTags, "unavailable")
		}
		if r.FallbackUsed {
			stateTags = append(stateTags, "fallback")
		}

		target := r.EffectiveTarget.Normalized()
		if target.IsEmpty() {
			target = r.Target.Normalized()
		}

		line := fmt.Sprintf("- %s [%s] %s", fallbackDash(r.Name), strings.Join(stateTags, ", "), formatRoleTarget(target))
		if target.Effort != "" {
			line += fmt.Sprintf(" effort=%s", target.Effort)
		}
		if mode := strings.TrimSpace(string(r.AccessMode)); mode != "" {
			line += fmt.Sprintf(" access=%s", mode)
		}
		line += fmt.Sprintf(" ephemeral=%v", r.Ephemeral)
		if reason := strings.TrimSpace(r.UnavailableReason); reason != "" && !r.Available {
			line += fmt.Sprintf(" reason=%q", reason)
		}
		if when := strings.TrimSpace(r.When); when != "" {
			line += fmt.Sprintf(" when=%q", when)
		}
		_, _ = fmt.Fprintln(w, line)
	}
}

func formatRoleTarget(t protocol.ModelRoleTarget) string {
	n := t.Normalized()
	switch {
	case n.Harness != "" && n.Model != "":
		return fmt.Sprintf("%s/%s", n.Harness, n.Model)
	case n.Harness != "":
		return string(n.Harness)
	case n.Model != "":
		return n.Model
	default:
		return "-"
	}
}

func formatPeerSpawn(w io.Writer, res protocol.PeerSpawnResult) {
	line := fmt.Sprintf("spawned %s", fallbackDash(res.Session.ID))
	if role := strings.TrimSpace(res.Session.Role); role != "" {
		line += fmt.Sprintf(" role=%s", role)
	}
	line += fmt.Sprintf(" harness=%s model=%s effort=%s worktree=%s dispatched=%v hop=%d",
		fallbackDash(string(res.Session.Harness)),
		fallbackDash(res.Session.Model),
		fallbackDash(res.Session.ReasoningEffort),
		fallbackDash(res.Session.WorktreeID),
		res.Dispatched,
		res.HopDepth,
	)
	if res.Session.Ephemeral {
		line += " (ephemeral)"
	}
	if res.Session.Title != "" {
		line += fmt.Sprintf(" title=%q", res.Session.Title)
	}
	if res.Session.SourceContext != nil && strings.TrimSpace(res.Session.SourceContext.Branch) != "" {
		line += fmt.Sprintf(" branch=%s", strings.TrimSpace(res.Session.SourceContext.Branch))
	}
	if res.Message != nil && res.Message.ID != "" {
		line += fmt.Sprintf(" msg=%s", res.Message.ID)
	}
	_, _ = fmt.Fprintln(w, line)
}

func formatPeerSpawnAndWait(w io.Writer, res SpawnAndWaitResult) {
	formatPeerSpawn(w, res.PeerSpawnResult)
	if res.Wait != nil {
		var harness protocol.HarnessKind
		if res.Wait.Presence != nil && res.Wait.Presence.Harness != "" {
			harness = res.Wait.Presence.Harness
		} else {
			harness = res.Session.Harness
		}
		formatPeerWaitWithHarness(w, *res.Wait, harness)
	}
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
