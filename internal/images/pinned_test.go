package images

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

func TestToolchainImagesMatchPinnedEnv(t *testing.T) {
	file, err := os.Open("../../scripts/oci-toolchains.env")
	if err != nil {
		t.Fatalf("open oci-toolchains.env: %v", err)
	}
	defer file.Close()
	var env []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		_, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("invalid env line %q", line)
		}
		env = append(env, value)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(env) != len(ToolchainImages) {
		t.Fatalf("toolchain count env=%d code=%d", len(env), len(ToolchainImages))
	}
	for i := range env {
		if env[i] != ToolchainImages[i] {
			t.Fatalf("toolchain pin mismatch at %d: env=%q code=%q", i, env[i], ToolchainImages[i])
		}
	}
}
