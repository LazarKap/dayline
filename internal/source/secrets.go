package source

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/LazarKap/dayline/internal/config"
)

// What a connected source needs (tokens, site, account) is one JSON object per source. On macOS it lives in the
// Keychain; elsewhere, or with DAYLINE_SECRETS=file, in secrets.json next to the config, readable only by its owner.

const service = "dayline"

func keychain() bool { return runtime.GOOS == "darwin" && os.Getenv("DAYLINE_SECRETS") != "file" }

func secretsFile() string { return filepath.Join(filepath.Dir(config.Path()), "secrets.json") }

func readFile() map[string]map[string]string {
	all := map[string]map[string]string{}
	if b, err := os.ReadFile(secretsFile()); err == nil {
		json.Unmarshal(b, &all)
	}
	return all
}

func writeFile(all map[string]map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(secretsFile()), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(all)
	return os.WriteFile(secretsFile(), b, 0o600)
}

// Load returns what was stored for a source; ok is false when it is not connected.
func Load(name string) (creds map[string]string, ok bool) {
	if !keychain() {
		creds, ok = readFile()[name]
		return creds, ok
	}
	out, err := exec.Command("security", "find-generic-password", "-s", service, "-a", name, "-w").Output()
	if err != nil {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	return creds, err == nil && json.Unmarshal(b, &creds) == nil
}

func save(name string, creds map[string]string) error {
	if !keychain() {
		all := readFile()
		all[name] = creds
		return writeFile(all)
	}
	b, _ := json.Marshal(creds)
	// The value goes in on stdin, not as an argument other processes could read; base64 needs no quoting.
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s " + service + " -a " + name + " -w " +
		base64.StdEncoding.EncodeToString(b) + "\n")
	err := cmd.Run()
	if _, ok := Load(name); err != nil || !ok { // security -i does not report a failed command
		return errors.New("the Keychain did not store it (DAYLINE_SECRETS=file uses a file instead)")
	}
	return nil
}

// Remove forgets a source. Removing one that is not connected is not an error.
func Remove(name string) error {
	if !keychain() {
		all := readFile()
		delete(all, name)
		return writeFile(all)
	}
	exec.Command("security", "delete-generic-password", "-s", service, "-a", name).Run()
	return nil
}

// Connected lists the sources that have something stored, in the order of All.
func Connected() (names []string) {
	for _, s := range All {
		if _, ok := Load(s.Name); ok {
			names = append(names, s.Name)
		}
	}
	return names
}
