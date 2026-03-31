package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorePackagesDoNotReintroduceExposureModel(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	targets := []string{filepath.Join(root, "gateway", "domain"), filepath.Join(root, "hostbuilder"), filepath.Join(root, "transport")}
	forbidden := []string{"Attr" + "Exposure" + "Code", "Bound" + "Exposure", "Exposure" + "ID", "X-HOS-" + "Exposure-Code"}
	allowedContains := []string{"base_" + "exposures has been removed", "RejectsLegacyExposureSource"}
	for _, target := range targets {
		err := filepath.Walk(target, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "legacy_model_guard_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(body)
			for _, token := range forbidden {
				if strings.Contains(text, token) {
					allowed := false
					for _, marker := range allowedContains {
						if strings.Contains(text, marker) {
							allowed = true
							break
						}
					}
					if !allowed {
						t.Fatalf("forbidden token %q found in %s", token, path)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", target, err)
		}
	}
}
