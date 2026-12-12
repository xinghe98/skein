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
	return []adapter.Driver{
		acp.NewOpenCodeDriver(config.HarnessBinary(cfg, "opencode")),
		acp.NewAntigravityDriver(config.HarnessBinary(cfg, "agy")),
		acp.NewDroidDriver(config.HarnessBinary(cfg, "droid")),
		codex.NewDriver(config.HarnessBinary(cfg, "codex")),
		omp.NewDriver(config.HarnessBinary(cfg, "omp")),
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
	if agyBin := config.HarnessBinary(cfg, "agy"); agyBin != "" && overrides["agy"] == "" {
		overrides["agy"] = agyBin
	}
	if droidBin := config.HarnessBinary(cfg, "droid"); droidBin != "" && overrides["droid"] == "" {
		overrides["droid"] = droidBin
	}
	if len(overrides) == 0 {
		return nil
	}
	return overrides
}
