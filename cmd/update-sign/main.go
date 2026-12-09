// Command update-sign generates and signs distribution metadata.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"encryption-assistant/internal/output"
	"encryption-assistant/internal/update"
)

func main() {
	flags := flag.NewFlagSet("update-sign", flag.ExitOnError)
	private := flags.String("key", "", "update signing key file")
	public := flags.String("public", "", "write new public key here and generate a signing key")
	dist := flags.String("dist", "dist", "distribution directory")
	expected := flags.String("expected-public", "", "verify the signing seed matches this public key")
	expiration := flags.Duration("expires-in", 180*24*time.Hour, "manifest validity")
	flags.Parse(os.Args[1:])
	if *private == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "-key is required")
		os.Exit(2)
	}
	var err error
	if *public != "" {
		err = generate(*private, *public)
	} else {
		err = sign(*private, *dist, *expected, *expiration)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write(path string, data []byte) error {
	return output.Write(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func generate(privatePath, publicPath string) error {
	if err := output.Check(privatePath); err != nil {
		return err
	}
	if err := output.Check(publicPath); err != nil {
		return err
	}
	if left, err := filepath.Abs(privatePath); err == nil {
		if right, err := filepath.Abs(publicPath); err == nil && left == right {
			return errors.New("use separate private and public paths")
		}
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	defer clear(private)
	seed := private.Seed()
	defer clear(seed)
	privateHex := []byte(hex.EncodeToString(seed))
	defer clear(privateHex)
	if err := write(privatePath, privateHex); err != nil {
		return err
	}
	return write(publicPath, []byte(hex.EncodeToString(public)))
}

func sign(path, dist, expected string, validity time.Duration) error {
	if validity <= 0 || validity > 365*24*time.Hour {
		return errors.New("invalid manifest validity")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	text, err := io.ReadAll(io.LimitReader(file, 129))
	file.Close()
	defer clear(text)
	if err != nil {
		return err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(text)))
	defer clear(seed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("invalid Ed25519 signing seed")
	}
	private := ed25519.NewKeyFromSeed(seed)
	defer clear(private)
	if expected != "" {
		text, err := os.ReadFile(expected)
		if err != nil {
			return err
		}
		public, err := hex.DecodeString(strings.TrimSpace(string(text)))
		if err != nil || !bytes.Equal(public, private.Public().(ed25519.PublicKey)) {
			return errors.New("the update signing seed does not match the configured public key")
		}
	}
	version, err := os.ReadFile("VERSION")
	if err != nil {
		return err
	}
	manifest := update.Manifest{Version: strings.TrimSpace(string(version)), Expires: time.Now().UTC().Add(validity).Truncate(time.Second), Artifacts: map[string]update.Artifact{}}
	prefix := "encryption-assistant-" + manifest.Version + "-"
	for _, target := range []string{"linux-x86_64", "linux-arm64", "linux-loongarch64-cli", "windows-x86_64", "windows-arm64", "macos-intel-x86_64", "macos-apple-silicon-arm64"} {
		name := prefix + target + ".zip"
		artifact, err := os.Open(filepath.Join(dist, name))
		if err != nil {
			return err
		}
		digest := sha256.New()
		size, err := io.Copy(digest, artifact)
		artifact.Close()
		if err != nil {
			return err
		}
		manifest.Artifacts[target] = update.Artifact{Name: name, Size: size, SHA256: hex.EncodeToString(digest.Sum(nil))}
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	body := append(data, '\n')
	for _, out := range []string{"update-manifest.json", "update-manifest.sig"} {
		if err := output.Check(filepath.Join(dist, out)); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(dist, "update-manifest.json"), body); err != nil {
		return err
	}
	return write(filepath.Join(dist, "update-manifest.sig"), ed25519.Sign(private, body))
}
