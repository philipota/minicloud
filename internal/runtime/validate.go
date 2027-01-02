package runtime

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

var envKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var imageRefRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:+-]*$`)
var imageDigestRE = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)
var volumeOwnerRE = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
var tmpfsRE = regexp.MustCompile(`^/[A-Za-z0-9._/-]+(:[A-Za-z0-9=.,-]+)?$`)
var sidecarNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
var capabilityRE = regexp.MustCompile(`^(CAP_)?[A-Z0-9_]+$`)
var hostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)
var userSpecRE = regexp.MustCompile(`^[0-9]+(:[0-9]+)?$`)

// ValidateImageRef rejects image references that could be interpreted as Podman
// options or contain whitespace/control characters. It requires an immutable
// SHA-256 digest (registry/name[:tag]@sha256:<64 hex>) for every container image.
func ValidateImageRef(image string) error {
	image = strings.TrimSpace(image)
	if image == "" {
		return fmt.Errorf("image requise")
	}
	if strings.HasPrefix(image, "-") || strings.Contains(image, "://") || strings.ContainsAny(image, " \t\r\n\x00\"'\\") {
		return fmt.Errorf("référence d'image invalide: %q", image)
	}
	if !imageRefRE.MatchString(image) || strings.HasPrefix(image, "/") || strings.HasSuffix(image, "/") || strings.Contains(image, "//") {
		return fmt.Errorf("référence d'image invalide: %q", image)
	}
	at := strings.LastIndex(image, "@")
	if at <= 0 || strings.Contains(image[:at], "@") {
		return fmt.Errorf("image non épinglée: digest sha256 requis (format nom:tag@sha256:<64 hex>): %q", image)
	}
	if !imageDigestRE.MatchString(image[at+1:]) {
		return fmt.Errorf("digest sha256 invalide pour l'image: %q", image)
	}
	return nil
}

func validateArgv(name string, values []string) error {
	for _, value := range values {
		if strings.ContainsAny(value, "\r\n\x00") {
			return fmt.Errorf("caractère de contrôle interdit dans %s", name)
		}
	}
	return nil
}

func ValidateServiceSpec(spec ServiceSpec) error {
	if strings.TrimSpace(spec.ResourceUID) == "" {
		return fmt.Errorf("resource uid requis")
	}
	if err := ValidateImageRef(spec.Image); err != nil {
		return err
	}
	if err := validateArgv("command", spec.Command); err != nil {
		return err
	}
	if err := validateArgv("args", spec.Args); err != nil {
		return err
	}
	if spec.HostNetwork && spec.HostLoopback {
		return fmt.Errorf("HostNetwork et HostLoopback sont incompatibles")
	}
	for _, device := range spec.Devices {
		if device != "/dev/fuse" {
			return fmt.Errorf("device non autorisé: %q (allowlist: /dev/fuse)", device)
		}
	}
	if strings.TrimSpace(spec.VolumeOwner) != "" && !volumeOwnerRE.MatchString(strings.TrimSpace(spec.VolumeOwner)) {
		return fmt.Errorf("propriétaire de volume invalide: %q", spec.VolumeOwner)
	}
	for _, opt := range spec.SecurityOpts {
		switch strings.TrimSpace(opt) {
		case "label=disable", "seccomp=unconfined":
		default:
			return fmt.Errorf("option de sécurité non autorisée: %q", opt)
		}
	}
	for _, mount := range spec.Tmpfs {
		if len(mount) > 256 || !tmpfsRE.MatchString(mount) || strings.Contains(mount, "..") {
			return fmt.Errorf("tmpfs invalide: %q", mount)
		}
	}
	for _, port := range spec.Ports {
		if bind := strings.TrimSpace(port.BindAddress); bind != "" {
			if net.ParseIP(bind) == nil {
				return fmt.Errorf("adresse d'écoute de port invalide: %q", port.BindAddress)
			}
		}
		if port.ContainerPortEnd == 0 && port.HostPortEnd == 0 {
			continue
		}
		if !port.NoTLS {
			return fmt.Errorf("port %q: plage de ports réservée aux ports NoTLS", port.Name)
		}
		if port.ContainerPort <= 0 || port.ContainerPortEnd <= port.ContainerPort || port.ContainerPortEnd > 65535 {
			return fmt.Errorf("port %q: plage de ports conteneur invalide", port.Name)
		}
		if port.HostPort <= 0 || port.HostPortEnd <= port.HostPort || port.HostPortEnd > 65535 {
			return fmt.Errorf("port %q: plage de ports hôte invalide", port.Name)
		}
		if port.ContainerPortEnd-port.ContainerPort > 1023 || port.ContainerPortEnd-port.ContainerPort != port.HostPortEnd-port.HostPort {
			return fmt.Errorf("port %q: plage de ports invalide (max 1024 ports, tailles hôte/conteneur identiques)", port.Name)
		}
		proto := strings.ToLower(strings.TrimSpace(port.Protocol))
		if proto != "udp" && proto != "tcp" {
			return fmt.Errorf("port %q: protocole de plage invalide %q", port.Name, port.Protocol)
		}
	}
	for _, capability := range spec.Capabilities {
		if !capabilityRE.MatchString(strings.TrimSpace(capability)) {
			return fmt.Errorf("capacité invalide: %q", capability)
		}
	}
	if err := validateEnvMaps("Env", "SecretEnv", spec.Env, spec.SecretEnv); err != nil {
		return err
	}
	validateFileMounts := func(label string, files []FileMount) error {
		for _, file := range files {
			path := file.Path
			if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") ||
				strings.ContainsAny(path, "\r\n\x00") || strings.ContainsAny(path, ":,") {
				return fmt.Errorf("%s invalide: %q", label, path)
			}
			if file.Secret {
				return fmt.Errorf("%s secret %q: les secrets fichiers doivent être déclarés en SecretBinding (projection secret-sync)", label, path)
			}
		}
		return nil
	}
	if err := validateFileMounts("chemin de fichier", spec.Files); err != nil {
		return err
	}
	if err := validateSecretBindings(spec.SecretBindings); err != nil {
		return err
	}
	seenBridges := map[string]bool{}
	for _, bridge := range spec.TCPTLSBridges {
		name := strings.TrimSpace(bridge.Name)
		if !sidecarNameRE.MatchString(name) || name == "msi" || name == "tls" || name == "pod" || name == "secret-sync" {
			return fmt.Errorf("nom de bridge TLS invalide: %q", bridge.Name)
		}
		if seenBridges[name] {
			return fmt.Errorf("bridge TLS dupliqué: %q", name)
		}
		seenBridges[name] = true
		if bridge.ListenPort <= 0 || bridge.ListenPort > 65535 {
			return fmt.Errorf("port d'écoute bridge TLS invalide: %d", bridge.ListenPort)
		}
		if bridge.TargetPort <= 0 || bridge.TargetPort > 65535 {
			return fmt.Errorf("port cible bridge TLS invalide: %d", bridge.TargetPort)
		}
		if host := strings.TrimSpace(bridge.TargetHost); host == "" || strings.ContainsAny(host, " \t\r\n\x00/") {
			return fmt.Errorf("hôte cible bridge TLS invalide: %q", bridge.TargetHost)
		}
		if name := strings.TrimSpace(bridge.ServerName); name == "" || strings.ContainsAny(name, " \t\r\n\x00/") || !hostRE.MatchString(name) {
			return fmt.Errorf("nom serveur bridge TLS invalide: %q", bridge.ServerName)
		}
	}
	seenSidecars := map[string]bool{}
	for _, sidecar := range spec.Sidecars {
		name := strings.TrimSpace(sidecar.Name)
		if !sidecarNameRE.MatchString(name) || name == "msi" || name == "tls" || name == "pod" || name == "secret-sync" {
			return fmt.Errorf("nom de sidecar invalide: %q", sidecar.Name)
		}
		if seenSidecars[name] {
			return fmt.Errorf("sidecar dupliqué: %q", name)
		}
		seenSidecars[name] = true
		if err := ValidateImageRef(sidecar.Image); err != nil {
			return fmt.Errorf("sidecar %s: %w", name, err)
		}
		if err := validateArgv("sidecar command", sidecar.Command); err != nil {
			return err
		}
		if err := validateArgv("sidecar args", sidecar.Args); err != nil {
			return err
		}
		if err := validateEnvMaps("sidecar "+name+" Env", "sidecar "+name+" SecretEnv", sidecar.Env, sidecar.SecretEnv); err != nil {
			return err
		}
		if user := strings.TrimSpace(sidecar.User); user != "" && !userSpecRE.MatchString(user) {
			return fmt.Errorf("utilisateur sidecar invalide: %q", sidecar.User)
		}
		for _, capability := range sidecar.Capabilities {
			if !capabilityRE.MatchString(strings.TrimSpace(capability)) {
				return fmt.Errorf("capacité sidecar invalide: %q", capability)
			}
		}
		for _, mount := range sidecar.Tmpfs {
			if len(mount) > 256 || !tmpfsRE.MatchString(mount) || strings.Contains(mount, "..") {
				return fmt.Errorf("tmpfs sidecar invalide: %q", mount)
			}
		}
		if err := validateFileMounts("chemin de fichier sidecar "+name, sidecar.Files); err != nil {
			return err
		}
		seenFiles := map[string]bool{}
		for _, f := range sidecar.Files {
			path := strings.TrimSpace(f.Path)
			if seenFiles[path] {
				return fmt.Errorf("fichier sidecar %s dupliqué: %q", name, path)
			}
			seenFiles[path] = true
		}
		if err := validateSecretBindings(sidecar.SecretBindings); err != nil {
			return fmt.Errorf("sidecar %s: %w", name, err)
		}
	}
	return nil
}

// validateSecretBindings validates projected file-secret bindings. Paths are
// relative to the projected volume and must not escape it; modes are restricted
// to owner/group-only read permissions (0600/0640/0440).
func validateSecretBindings(bindings []SecretBinding) error {
	seen := map[string]bool{}
	for _, b := range bindings {
		name := strings.TrimSpace(b.Name)
		if name == "" {
			return fmt.Errorf("nom de binding secret requis")
		}
		if seen[name] {
			return fmt.Errorf("binding secret dupliqué: %q", name)
		}
		seen[name] = true
		if strings.ContainsAny(name, "\r\n\x00") {
			return fmt.Errorf("nom de binding secret invalide: %q", name)
		}
		ref := strings.TrimSpace(b.Ref)
		if ref == "" {
			return fmt.Errorf("référence de binding secret requise pour %q", name)
		}
		if strings.ContainsAny(ref, "\r\n\x00") {
			return fmt.Errorf("référence de binding secret invalide pour %q", name)
		}
		path := strings.TrimSpace(b.Path)
		if path == "" {
			return fmt.Errorf("chemin de binding secret requis pour %q", name)
		}
		if strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.ContainsAny(path, "\r\n\x00:,") {
			return fmt.Errorf("chemin de binding secret invalide pour %q: %q", name, b.Path)
		}
		if b.Mode != 0 && b.Mode != 0o600 && b.Mode != 0o640 && b.Mode != 0o440 && b.Mode != 0o400 {
			return fmt.Errorf("mode de binding secret invalide pour %q: %#o", name, b.Mode)
		}
		switch b.ReloadMode {
		case "", "file-reload", "container-restart":
		default:
			return fmt.Errorf("mode de rechargement de binding secret invalide pour %q: %q", name, b.ReloadMode)
		}
	}
	return nil
}

func validateEnvMaps(envLabel, secretLabel string, env, secretEnv map[string]string) error {
	for key := range env {
		if _, dup := secretEnv[key]; dup {
			return fmt.Errorf("variable %q présente à la fois dans Env et SecretEnv", key)
		}
	}
	for _, bucket := range []struct {
		name   string
		values map[string]string
	}{
		{name: envLabel, values: env},
		{name: secretLabel, values: secretEnv},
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
