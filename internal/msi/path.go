// Package msi implements the local managed-system-identity sidecar and the
// certificate assertions used to obtain short-lived platform tokens.
package msi

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const (
	// CertMountDir is the read-only mount point holding the sidecar's
	// managed-identity certificate and private key. Only the sidecar container
	// mounts this directory; the application container never sees it.
	CertMountDir = "/run/minicloud/msi"
	// CertFile is the leaf certificate inside CertMountDir.
	CertFile = CertMountDir + "/cert.pem"
	// KeyFile is the PKCS#8 private key inside CertMountDir.
	KeyFile = CertMountDir + "/key.pem"
	// FullChainFile is the leaf+intermediate+root chain inside CertMountDir.
	FullChainFile = CertMountDir + "/fullchain.pem"
	// CAFile is the internal trust bundle inside CertMountDir.
	CAFile = CertMountDir + "/ca.crt"
	// SidecarListenAddr is the pod-local address exposed by the MSI sidecar.
	// It is never published outside the pod.
	SidecarListenAddr = "127.0.0.1:42690"
	// SidecarAuthorityURL is the authority host injected into workloads.
	SidecarAuthorityURL = "http://127.0.0.1:42690"
	// TokenTTLSeconds is the fallback lifetime of minted MSI access tokens.
	// The control plane issues 5-minute tokens by default to bound the window
	// for any external validator that deliberately checks JWTs offline.
	TokenTTLSeconds = 5 * 60
	// SidecarContainerSuffix names the twin container in the pod.
	SidecarContainerSuffix = "-msi"
	// SidecarBinaryPath is where the sidecar binary is mounted in the sidecar
	// container.
	SidecarBinaryPath = "/usr/local/bin/minicloud-msi-agent"
)

var uidRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// LeafName maps a resource UID to its PKI leaf directory name.
func LeafName(resourceUID string) string { return "msi-" + resourceUID }

// IdentityLeafName maps a managed identity to its PKI leaf name.
func IdentityLeafName(identityType, resourceUID, principalUID string) string {
	if identityType == "UserAssigned" {
		return "msi-uai-" + principalUID
	}
	return LeafName(resourceUID)
}

// CertDir returns the host sidecar bundle directory mounted read-only into the
// MSI sidecar. It contains the config and the certificates of the identities
// attached to the resource; the application container never mounts it.
func CertDir(stateDir, resourceUID string) (string, error) {
	if strings.TrimSpace(stateDir) == "" {
		return "", errors.New("state_dir requis pour l'attestation d'identité managée")
	}
	if !uidRE.MatchString(resourceUID) {
		return "", errors.New("resource uid invalide pour l'attestation d'identité")
	}
	return filepath.Join(stateDir, "msi", resourceUID), nil
}

// EnsureCertDir creates the per-resource certificate directory with 0700
// permissions and rejects symlinked or foreign-owned existing directories.
func EnsureCertDir(stateDir, resourceUID string) (string, error) {
	dir, err := CertDir(stateDir, resourceUID)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
			return "", err
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("répertoire de certificat d'identité invalide")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		if os.Geteuid() != 0 && int(st.Uid) != os.Geteuid() {
			return "", errors.New("répertoire de certificat d'identité n'appartient pas au service")
		}
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}
