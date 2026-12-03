// Package deps pins pure-Go Wave 1 & Wave 2 dependencies in go.mod/go.sum
// so parallel subagents can import them without concurrently mutating go.mod.
package deps

import (
	_ "github.com/BurntSushi/toml"
	_ "github.com/coder/acp-go-sdk"
	_ "github.com/coder/websocket"
	_ "golang.org/x/crypto/chacha20poly1305"
	_ "golang.org/x/crypto/ssh"
	_ "modernc.org/sqlite"
)
