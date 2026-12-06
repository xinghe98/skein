package protocol

// RelayCipherSuiteX25519ChaCha20Poly1305 names the canonical end-to-end AEAD
// cipher suite layered on top of any pluggable blind-forwarding relay backend
// (such as yetone/alma-relay). The relay transport wire protocol itself is
// decoupled behind internal/transport/relaybridge and never exposed here.
const RelayCipherSuiteX25519ChaCha20Poly1305 = "X25519-ChaCha20Poly1305"

