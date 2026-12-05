package main

import "testing"

func TestUnsignedModulesRequireExplicitLegacyOptInOutsideLoopback(t *testing.T) {
	for _, mode := range []string{"managed", "proxy-viewer", "cluster", "local"} {
		t.Setenv("CLUSTERDESK_MODULE_DIR", "../../examples/modules")
		t.Setenv("CLUSTERDESK_MODULE_PUBLIC_KEY", "")
		t.Setenv("CLUSTERDESK_ALLOW_UNSIGNED_V1", "")
		_, err := loadModules(mode)
		if (err == nil) != (mode == "local") {
			t.Fatalf("%s default: %v", mode, err)
		}
		t.Setenv("CLUSTERDESK_ALLOW_UNSIGNED_V1", "true")
		if _, err = loadModules(mode); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CLUSTERDESK_MODULE_PUBLIC_KEY", "../../internal/catalog/viewers/public.pem")
		if _, err = loadModules(mode); err == nil {
			t.Fatal("legacy flag bypassed configured key")
		}
	}
}
