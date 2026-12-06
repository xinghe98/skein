package transport

// RegistryOption customizes dialers installed by NewDefaultRegistry.
type RegistryOption func(*defaultRegistryOptions)

type defaultRegistryOptions struct {
	localDialer   *LocalDialer
	sshOptions    SSHOptions
	sshDialer     *SSHDialer
	wssDialer     *WSSDialer
	relayProvider RelayProvider
	relayDialer   *RelayDialer
}

// WithLocalDialer overrides the default LocalDialer in NewDefaultRegistry.
func WithLocalDialer(d *LocalDialer) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.localDialer = d
	}
}

// WithSSHOptions configures the SSHDialer installed by NewDefaultRegistry.
func WithSSHOptions(opts SSHOptions) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.sshOptions = opts
	}
}

// WithSSHDialer overrides the SSHDialer installed by NewDefaultRegistry.
func WithSSHDialer(d *SSHDialer) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.sshDialer = d
	}
}

// WithWSSDialer overrides the WSSDialer installed by NewDefaultRegistry.
func WithWSSDialer(d *WSSDialer) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.wssDialer = d
	}
}

// WithRelayProvider configures the decoupled RelayProvider used by the
// default RelayDialer in NewDefaultRegistry when WithRelayDialer is not set.
func WithRelayProvider(p RelayProvider) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.relayProvider = p
	}
}

// WithRelayDialer overrides the RelayDialer installed by NewDefaultRegistry.
func WithRelayDialer(d *RelayDialer) RegistryOption {
	return func(o *defaultRegistryOptions) {
		o.relayDialer = d
	}
}

// NewDefaultRegistry constructs a transport Registry pre-wired with all four
// zero-telemetry transport channels: LocalDialer, SSHDialer, WSSDialer, and RelayDialer.
func NewDefaultRegistry(opts ...RegistryOption) *Registry {
	var cfg defaultRegistryOptions
	for _, fn := range opts {
		if fn != nil {
			fn(&cfg)
		}
	}

	local := cfg.localDialer
	if local == nil {
		local = NewLocalDialer()
	}
	sshD := cfg.sshDialer
	if sshD == nil {
		sshD = NewSSHDialer(cfg.sshOptions)
	}
	wssD := cfg.wssDialer
	if wssD == nil {
		wssD = NewWSSDialer()
	}
	relayD := cfg.relayDialer
	if relayD == nil {
		relayD = NewRelayDialerWithProvider(cfg.relayProvider)
	}

	reg := NewRegistry()
	reg.Register(local)
	reg.Register(sshD)
	reg.Register(wssD)
	reg.Register(relayD)
	return reg
}
