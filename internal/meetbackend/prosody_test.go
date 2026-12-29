package meetbackend

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProsodyModuleRoomPolicyExpiryExtensionRevocationAndGuestLobbyBehavior(t *testing.T) {
	var lua string
	for _, candidate := range []string{"lua", "lua5.4", "lua5.3", "luajit"} {
		if path, err := exec.LookPath(candidate); err == nil {
			lua = path
			break
		}
	}
	if lua == "" {
		t.Skip("interpréteur Lua absent; test comportemental du module Prosody ignoré")
	}
	modulePath, err := filepath.Abs(filepath.Join("prosody", "mod_minicloud_rooms.lua"))
	if err != nil {
		t.Fatal(err)
	}
	harnessPath, err := filepath.Abs(filepath.Join("prosody", "testdata", "mod_minicloud_rooms_harness.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(modulePath); err != nil {
		t.Fatalf("module Lua introuvable: %v", err)
	}
	cmd := exec.Command(lua, harnessPath, modulePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("test comportemental Lua échoué: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "mod_minicloud_rooms_harness: OK") {
		t.Fatalf("sortie inattendue du harness Lua: %s", out)
	}
}
