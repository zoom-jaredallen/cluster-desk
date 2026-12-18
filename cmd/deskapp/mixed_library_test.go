package main

import "testing"

func TestLockedLibraryAndDisabledCollector(t *testing.T) {
	for _, mode := range []string{"valid", "unset", "enabled", "otherMinor", "multipleLibraries", "alias", "unlocked", "resource"} {
		t.Run(mode, func(t *testing.T) {
			deps := []chartDependency{{Name: "collector", Version: "0.61.*", Repository: "https://charts.invalid", Extra: map[string]any{"condition": "collector.enabled"}}, {Name: "common", Version: "0.4.*", Repository: "https://charts.invalid"}}
			locks := append([]chartDependency(nil), deps...)
			locks[0].Version = "0.61.0"
			locks[0].Extra = nil
			locks[1].Version = "0.4.7"
			v := libraryInspection{declared: deps, locked: locks, fixed: map[string]any{"collector": map[string]any{"enabled": mode == "enabled"}}, children: map[string]*chartChild{
				"collector": {API: "v2", Name: "collector", Version: "0.61.0", Type: "application"},
				"common":    {API: "v2", Name: "common", Version: "0.4.7", Type: "library", libraryFilesOnly: true},
			}}
			switch mode {
			case "unset":
				v.fixed = nil
			case "otherMinor":
				deps[0].Version = "0.6.*"
			case "multipleLibraries":
				deps[0].Extra = nil
				v.children["collector"].Type = "library"
				v.children["collector"].libraryFilesOnly = true
			case "alias":
				deps[0].Extra["alias"] = "proxy"
			case "unlocked":
				locks[0].Version = "0.61.1"
			case "resource":
				v.children["common"].libraryFilesOnly = false
			}
			if v.valid() != (mode == "valid") {
				t.Fatalf("incorrect dependency decision for %s", mode)
			}
		})
	}
}
