package adapter

import (
	"context"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

type stubRegistryDriver struct {
	kind   protocol.HarnessKind
	binary string
}

func (d *stubRegistryDriver) Kind() protocol.HarnessKind { return d.kind }
func (d *stubRegistryDriver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{Kind: d.kind, Available: true, BinaryPath: d.binary}, nil
}
func (d *stubRegistryDriver) StartSession(ctx context.Context, cfg SessionConfig) (SessionHandle, error) {
	return nil, nil
}

func TestDriverFactoryRegistry(t *testing.T) {
	const testKind protocol.HarnessKind = "test-pluggable-harness"
	protocol.RegisterHarnessDescriptor(protocol.HarnessDescriptor{
		Kind:        testKind,
		DisplayName: "Test Pluggable",
		ShortLabel:  "Pluggable",
		Order:       77,
		Structured:  true,
	})
	defer protocol.UnregisterHarnessDescriptor(testKind)

	RegisterDriverFactory(testKind, func(opts DriverBuildOptions) Driver {
		return &stubRegistryDriver{kind: testKind, binary: opts.BinaryOverride}
	})
	defer UnregisterDriverFactory(testKind)

	drivers := BuildRegisteredDrivers(func(kind protocol.HarnessKind) DriverBuildOptions {
		if kind == testKind {
			return DriverBuildOptions{BinaryOverride: "/opt/pluggable/bin"}
		}
		return DriverBuildOptions{}
	})

	var found *stubRegistryDriver
	for _, drv := range drivers {
		if sd, ok := drv.(*stubRegistryDriver); ok && sd.kind == testKind {
			found = sd
			break
		}
	}
	if found == nil {
		t.Fatalf("expected dynamically registered driver %q in BuildRegisteredDrivers", testKind)
	}
	if found.binary != "/opt/pluggable/bin" {
		t.Fatalf("expected binary override propagated, got %q", found.binary)
	}
}
