package adapter

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

// DriverBuildOptions carries optional per-harness runtime overrides resolved from config.toml
// when constructing registered harness drivers.
type DriverBuildOptions struct {
	BinaryOverride string
	UpgradeCommand []string
}

// DriverFactory constructs a harness Driver given its resolved DriverBuildOptions.
type DriverFactory func(opts DriverBuildOptions) Driver

var (
	driverFactoriesMu sync.RWMutex
	driverFactories   = map[protocol.HarnessKind]DriverFactory{}
)

// RegisterDriverFactory registers a pluggable harness DriverFactory under kind.
// Built-in drivers (ACP OpenCode/Antigravity/Droid, Codex, OMP) register their factories
// so cmd/skeind builds all drivers dynamically without hardcoding each harness constructor.
func RegisterDriverFactory(kind protocol.HarnessKind, factory DriverFactory) {
	norm := protocol.NormalizeHarnessKind(string(kind))
	if norm == "" || factory == nil {
		return
	}
	driverFactoriesMu.Lock()
	driverFactories[norm] = factory
	driverFactoriesMu.Unlock()
}

// UnregisterDriverFactory removes a registered DriverFactory (primarily for unit tests).
func UnregisterDriverFactory(kind protocol.HarnessKind) {
	norm := protocol.NormalizeHarnessKind(string(kind))
	if norm == "" {
		return
	}
	driverFactoriesMu.Lock()
	delete(driverFactories, norm)
	driverFactoriesMu.Unlock()
}

// RegisteredDriverKinds returns all HarnessKinds with a registered DriverFactory in canonical order.
func RegisteredDriverKinds() []protocol.HarnessKind {
	driverFactoriesMu.RLock()
	kinds := make([]protocol.HarnessKind, 0, len(driverFactories))
	for k := range driverFactories {
		kinds = append(kinds, k)
	}
	driverFactoriesMu.RUnlock()
	sort.Slice(kinds, func(i, j int) bool {
		oi, oj := protocol.HarnessOrder(kinds[i]), protocol.HarnessOrder(kinds[j])
		if oi != oj {
			return oi < oj
		}
		return kinds[i] < kinds[j]
	})
	return kinds
}

// BuildRegisteredDrivers instantiates every registered DriverFactory in canonical order,
// invoking resolveOpts (when non-nil) to supply per-harness config overrides.
func BuildRegisteredDrivers(resolveOpts func(kind protocol.HarnessKind) DriverBuildOptions) []Driver {
	kinds := RegisteredDriverKinds()
	driverFactoriesMu.RLock()
	factories := make([]DriverFactory, 0, len(kinds))
	orderedKinds := make([]protocol.HarnessKind, 0, len(kinds))
	for _, k := range kinds {
		if f, ok := driverFactories[k]; ok && f != nil {
			factories = append(factories, f)
			orderedKinds = append(orderedKinds, k)
		}
	}
	driverFactoriesMu.RUnlock()

	out := make([]Driver, 0, len(factories))
	for i, f := range factories {
		var opts DriverBuildOptions
		if resolveOpts != nil {
			opts = resolveOpts(orderedKinds[i])
			opts.BinaryOverride = strings.TrimSpace(opts.BinaryOverride)
			if len(opts.UpgradeCommand) > 0 {
				opts.UpgradeCommand = slices.Clone(opts.UpgradeCommand)
			}
		}
		if d := f(opts); d != nil {
			out = append(out, d)
		}
	}
	return out
}
