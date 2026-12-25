package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/philipota/minicloud/internal/pq"
)

const pqUsage = `usage:
  minicloudctl pq keygen --private-key FILE --public-key FILE
  minicloudctl pq seal --recipient FILE [--recipient FILE ...] --input FILE|- --output FILE|- [--associated-data TEXT] [--cipher chacha20-poly1305|aes-256-gcm] [--chunk-size N] [--pad-bucket N]
  minicloudctl pq open --identity FILE --input FILE --output FILE [--associated-data TEXT]
  minicloudctl pq inspect --file FILE
  minicloudctl pq sign --identity FILE --input FILE --signature FILE
  minicloudctl pq verify --public-key FILE --input FILE --signature FILE
  (utiliser - comme fichier d'entrée/sortie pour stdin/stdout)`

func readPQInput(env *Env, path string) ([]byte, error) {
	if path == "" || path == "-" {
		if env.Stdin == nil {
			return nil, errors.New("stdin indisponible")
		}
		return io.ReadAll(env.Stdin)
	}
	return os.ReadFile(path)
}

func writePQOutput(env *Env, path string, data []byte) error {
	if path == "" || path == "-" {
		if env.Stdout == nil {
			return errors.New("stdout indisponible")
		}
		_, err := env.Stdout.Write(data)
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pq-out-*")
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

func readPQAssociatedData(value, file string) ([]byte, error) {
	if value != "" && file != "" {
		return nil, errors.New("--associated-data et --associated-data-file sont exclusifs")
	}
	if file != "" {
		return os.ReadFile(file)
	}
	return []byte(value), nil
}

func runPQ(env *Env, globals Globals, args []string) int {
	_ = globals
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, pqUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(env.Stderr, err)
		return 1
	}
	newFlags := func(name string) *flag.FlagSet {
		fs := flag.NewFlagSet("pq "+name, flag.ContinueOnError)
		fs.SetOutput(env.Stderr)
		return fs
	}
	switch args[0] {
	case "keygen":
		fs := newFlags("keygen")
		privPath := fs.String("private-key", "", "private identity output file")
		pubPath := fs.String("public-key", "", "public key output file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *privPath == "" || *pubPath == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		priv, pub, err := pq.GenerateIdentity()
		if err != nil {
			return fail(err)
		}
		if err := pq.SavePrivateKey(*privPath, priv); err != nil {
			return fail(err)
		}
		if err := pq.SavePublicKey(*pubPath, pub); err != nil {
			return fail(err)
		}
		raw, _ := json.MarshalIndent(map[string]any{
			"fingerprint": pub.Fingerprint, "privateKeyFile": *privPath, "publicKeyFile": *pubPath,
			"type": "hybrid-x25519-mlkem768-mldsa65", "version": pq.Version,
		}, "", "  ")
		fmt.Fprintln(env.Stdout, string(raw))
		return 0
	case "seal":
		fs := newFlags("seal")
		var recipients stringListFlag
		input := fs.String("input", "-", "input file or - for stdin")
		output := fs.String("output", "-", "output file or - for stdout")
		associated := fs.String("associated-data", "", "associated data")
		associatedFile := fs.String("associated-data-file", "", "associated data file")
		cipherName := fs.String("cipher", pq.CipherChaCha, "chacha20-poly1305 or aes-256-gcm")
		chunkSize := fs.Int("chunk-size", pq.DefaultChunkSize, "payload chunk size")
		padBucket := fs.Int("pad-bucket", pq.DefaultPaddingBucket, "padding bucket size (0 disables padding)")
		fs.Var(&recipients, "recipient", "recipient public key file (repeatable)")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if len(recipients) == 0 {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		var publicKeys []pq.PublicKey
		for _, path := range recipients {
			pub, err := pq.LoadPublicKey(path)
			if err != nil {
				return fail(err)
			}
			publicKeys = append(publicKeys, pub)
		}
		plaintext, err := readPQInput(env, *input)
		if err != nil {
			return fail(err)
		}
		aad, err := readPQAssociatedData(*associated, *associatedFile)
		if err != nil {
			return fail(err)
		}
		padding := *padBucket
		if padding == 0 {
			padding = -1
		}
		sealed, err := pq.Seal(plaintext, publicKeys, pq.SealOptions{Cipher: *cipherName, ChunkSize: *chunkSize, PaddingBucket: padding}, aad)
		if err != nil {
			return fail(err)
		}
		if err := writePQOutput(env, *output, sealed); err != nil {
			return fail(err)
		}
		if *output != "-" && *output != "" {
			fmt.Fprintf(env.Stdout, "enveloppe chiffrée: %s (%d octets)\n", *output, len(sealed))
		}
		return 0
	case "open":
		fs := newFlags("open")
		identityPath := fs.String("identity", "", "private identity file")
		input := fs.String("input", "-", "input envelope file or - for stdin")
		output := fs.String("output", "-", "output file or - for stdout")
		associated := fs.String("associated-data", "", "associated data")
		associatedFile := fs.String("associated-data-file", "", "associated data file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *identityPath == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		identity, err := pq.LoadPrivateKey(*identityPath)
		if err != nil {
			return fail(err)
		}
		sealed, err := readPQInput(env, *input)
		if err != nil {
			return fail(err)
		}
		aad, err := readPQAssociatedData(*associated, *associatedFile)
		if err != nil {
			return fail(err)
		}
		plaintext, err := pq.Open(sealed, identity, aad)
		if err != nil {
			return fail(err)
		}
		if err := writePQOutput(env, *output, plaintext); err != nil {
			return fail(err)
		}
		if *output != "-" && *output != "" {
			fmt.Fprintf(env.Stdout, "enveloppe ouverte: %s (%d octets)\n", *output, len(plaintext))
		}
		return 0
	case "inspect":
		fs := newFlags("inspect")
		file := fs.String("file", "", "envelope file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *file == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return fail(err)
		}
		info, err := pq.InspectEnvelope(raw)
		if err != nil {
			return fail(err)
		}
		if err := writeLocalJSON(env.Stdout, info); err != nil {
			return fail(err)
		}
		return 0
	case "sign":
		fs := newFlags("sign")
		identityPath := fs.String("identity", "", "private identity file")
		input := fs.String("input", "-", "input file or - for stdin")
		signaturePath := fs.String("signature", "", "signature output file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *identityPath == "" || *signaturePath == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		identity, err := pq.LoadPrivateKey(*identityPath)
		if err != nil {
			return fail(err)
		}
		message, err := readPQInput(env, *input)
		if err != nil {
			return fail(err)
		}
		signature, err := pq.Sign(identity, message)
		if err != nil {
			return fail(err)
		}
		if err := writePQOutput(env, *signaturePath, signature); err != nil {
			return fail(err)
		}
		fmt.Fprintf(env.Stdout, "signature ML-DSA-65 créée: %s\n", *signaturePath)
		return 0
	case "verify":
		fs := newFlags("verify")
		publicPath := fs.String("public-key", "", "public key file")
		input := fs.String("input", "-", "input file or - for stdin")
		signaturePath := fs.String("signature", "", "signature file")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		if *publicPath == "" || *signaturePath == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		public, err := pq.LoadPublicKey(*publicPath)
		if err != nil {
			return fail(err)
		}
		message, err := readPQInput(env, *input)
		if err != nil {
			return fail(err)
		}
		signature, err := os.ReadFile(*signaturePath)
		if err != nil {
			return fail(err)
		}
		if err := pq.Verify(public, message, signature); err != nil {
			return fail(err)
		}
		fmt.Fprintln(env.Stdout, "signature ML-DSA-65 valide")
		return 0
	default:
		if strings.TrimSpace(args[0]) == "" {
			fmt.Fprintln(env.Stderr, pqUsage)
			return 2
		}
		fmt.Fprintln(env.Stderr, pqUsage)
		return 2
	}
}
