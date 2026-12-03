package main

import (
	"strings"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/adapter/acp"
	"github.com/xinghe98/skein/internal/adapter/codex"
	"github.com/xinghe98/skein/internal/adapter/omp"
	"github.com/xinghe98/skein/internal/config"
)

func builtinDrivers(cfg config.AppConfig) []adapter.Driver {
	agyBinary := strings.TrimSpace(cfg.Harnesses["agy"].Binary)
	if agyBinary == "" {
		agyBinary = strings.TrimSpace(cfg.Harnesses["antigravity"].Binary)
	}
	return []adapter.Driver{
		acp.NewOpenCodeDriver(cfg.Harnesses["opencode"].Binary),
		acp.NewAntigravityDriver(agyBinary),
		codex.NewDriver(cfg.Harnesses["codex"].Binary),
		omp.NewDriver(cfg.Harnesses["omp"].Binary),
	}
}

func binaryOverrides(cfg config.AppConfig) map[string]string {
	if len(cfg.Harnesses) == 0 {
		return nil
	}
	overrides := make(map[string]string, len(cfg.Harnesses))
	for kind, hc := range cfg.Harnesses {
		if trimmed := strings.TrimSpace(hc.Binary); trimmed != "" {
			overrides[strings.ToLower(strings.TrimSpace(kind))] = trimmed
		}
	}
	if len(overrides) == 0 {
		return nil
	}
	return overrides
}
