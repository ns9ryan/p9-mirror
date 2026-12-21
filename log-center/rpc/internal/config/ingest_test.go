package config

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestIngestDeploymentConfigs(t *testing.T) {
	for _, path := range []string{"../../etc/log_center.yaml", "../../etc/logcenter.intranet.yaml"} {
		var c Config
		if err := conf.Load(path, &c); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := c.Ingest.Validate(c.Reporting.Enabled); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if got := c.Ingest.Memory.QueueCapacity; got != 10000 {
			t.Fatalf("%s: memory queue capacity = %d, want 10000", path, got)
		}
		c.Ingest.Mode = "memory"
		if err := c.Ingest.Validate(true); err != nil {
			t.Fatalf("%s memory variant: %v", path, err)
		}
		c.Ingest.Mode = "invalid"
		if err := c.Ingest.Validate(false); err == nil {
			t.Fatalf("%s: accepted an invalid mode with reporting disabled", path)
		}
	}
}

func TestMemoryIngestConfigWithoutKafka(t *testing.T) {
	var c Config
	raw := []byte("Name: log-center.rpc\nListenOn: 127.0.0.1:19089\nEventNodeID: 0\nReporting:\n  Enabled: true\nIngest:\n  Mode: memory\n  Memory:\n    QueueCapacity: 200\n")
	if err := conf.LoadFromYamlBytes(raw, &c); err != nil {
		t.Fatal(err)
	}
	if err := c.Ingest.Validate(c.Reporting.Enabled); err != nil {
		t.Fatal(err)
	}
}
