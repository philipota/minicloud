package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/configcrypt"
)

const configCryptoUsage = `usage:
  minicloudctl config encrypt --file FILE --output FILE --passphrase-file FILE [--format auto|json|dotenv|yaml]
  minicloudctl config decrypt --file FILE --output FILE --passphrase-file FILE [--format auto|json|dotenv|yaml]
  minicloudctl config rotate --file FILE --output FILE --passphrase-file FILE --new-passphrase-file FILE
  (utiliser --in-place à la place de --output pour remplacer le fichier source)`

func readConfigPassFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	pass := strings.TrimSpace(string(raw))
	if len(pass) < 8 {
		return "", fmt.Errorf("mot de passe trop court dans %s (min 8 caractères)", path)
	}
	return pass, nil
}

func writeConfigOutput(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func runConfigCrypto(env *Env, globals Globals, args []string) int {
	_ = globals
	out, errOut := io.Writer(env.Stdout), io.Writer(env.Stderr)
	if out == nil {
		out = io.Discard
	}
	if errOut == nil {
		errOut = io.Discard
	}
	if len(args) == 0 {
		fmt.Fprintln(errOut, configCryptoUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		return 1
	}
	sub := args[0]
	if sub != "encrypt" && sub != "decrypt" && sub != "rotate" {
		fmt.Fprintln(errOut, configCryptoUsage)
		return 2
	}
	var file, output, pass, newPass, format string
	var inPlace bool
	fs := flag.NewFlagSet("config "+sub, flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.StringVar(&file, "file", "", "input configuration file")
	fs.StringVar(&output, "output", "", "output configuration file")
	fs.StringVar(&pass, "passphrase-file", "", "passphrase file")
	fs.StringVar(&newPass, "new-passphrase-file", "", "new passphrase file (rotate)")
	fs.StringVar(&format, "format", "auto", "configuration format: auto|json|dotenv|yaml")
	fs.BoolVar(&inPlace, "in-place", false, "replace the input file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if file == "" || pass == "" || (output == "" && !inPlace) {
		fmt.Fprintln(errOut, configCryptoUsage)
		return 2
	}
	if sub == "rotate" && newPass == "" {
		fmt.Fprintln(errOut, configCryptoUsage)
		return 2
	}
	dest := output
	if inPlace {
		dest = file
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return fail(err)
	}
	passphrase, err := readConfigPassFile(pass)
	if err != nil {
		return fail(err)
	}
	var result []byte
	switch sub {
	case "encrypt":
		result, err = configcrypt.Encrypt(raw, passphrase, format)
	case "decrypt":
		result, err = configcrypt.Decrypt(raw, passphrase, format)
	case "rotate":
		newPassphrase, readErr := readConfigPassFile(newPass)
		if readErr != nil {
			return fail(readErr)
		}
		result, err = configcrypt.Rotate(raw, passphrase, newPassphrase)
	}
	if err != nil {
		return fail(err)
	}
	if err := writeConfigOutput(dest, result); err != nil {
		return fail(err)
	}
	fmt.Fprintf(out, "configuration %s: %s -> %s\n", sub, file, dest)
	return 0
}
