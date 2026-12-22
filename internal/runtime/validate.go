package runtime

import (
	"fmt"
	"regexp"
	"strings"
)

var envKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ValidateServiceSpec(spec ServiceSpec) error {
	if strings.TrimSpace(spec.ResourceUID) == "" {
		return fmt.Errorf("resource uid requis")
	}
	if strings.TrimSpace(spec.Image) == "" {
		return fmt.Errorf("image requise")
	}
	for key := range spec.Env {
		if _, dup := spec.SecretEnv[key]; dup {
			return fmt.Errorf("variable %q présente à la fois dans Env et SecretEnv", key)
		}
	}
	for _, bucket := range []struct {
		name   string
		values map[string]string
	}{
		{name: "Env", values: spec.Env},
		{name: "SecretEnv", values: spec.SecretEnv},
	} {
		for key, value := range bucket.values {
			if !envKeyRE.MatchString(key) {
				return fmt.Errorf("clé d'environnement invalide: %q", key)
			}
			if strings.ContainsAny(value, "\r\n\x00") {
				return fmt.Errorf("valeur de %s invalide pour la variable %q", bucket.name, key)
			}
		}
	}
	return nil
}
