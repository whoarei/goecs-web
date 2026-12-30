package password

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/term"
)

// Passwords are never command-line arguments. Non-interactive callers supply
// exactly one line. Preserve whitespace other than the final line ending.
func readPassword() ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, maxBytes+3))
		if bytes.HasSuffix(data, []byte("\n")) {
			data = bytes.TrimSuffix(data[:len(data)-1], []byte("\r"))
		}
		return data, err
	}
	prompt := func(label string) ([]byte, error) {
		fmt.Fprint(os.Stderr, label)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return b, err
	}
	first, err := prompt("New dashboard password (16–1024 bytes): ")
	if err != nil {
		return nil, err
	}
	second, err := prompt("Confirm password: ")
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(first, second) {
		return nil, errors.New("passwords do not match")
	}
	return first, nil
}

func Command(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "hash-password":
		plain, err := readPassword()
		if err != nil {
			return err
		}
		encoded, err := Hash(plain)
		if err != nil {
			return err
		}
		_, err = fmt.Println(encoded)
		return err
	case len(args) == 2 && args[0] == "configure-password":
		return configure(args[1], false)
	case len(args) == 2 && args[0] == "reset-password":
		return configure(args[1], true)
	default:
		return errors.New("usage: goecs-web [hash-password | configure-password FILE | reset-password FILE]")
	}
}

var simplePassword = regexp.MustCompile("^[a-zA-Z0-9_.@+=/-]+$")

// Only migrate unambiguous, single-line assignments. Never source a file
// as shell code or guess how a particular dotenv parser expanded a value.
func configure(path string, reset bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular configuration file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	at := -1
	var plain []byte
	var encoded string
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !strings.Contains(key, "WEB_PASSWORD") {
			continue
		}
		if !found || at != -1 || (key != "WEB_PASSWORD" && key != "WEB_PASSWORD_HASH") {
			return errors.New("ambiguous password assignment; check configuration")
		}
		at = i
		if (strings.HasPrefix(value, "'") || strings.HasPrefix(value, "\"")) &&
			(len(value) < 2 || value[len(value)-1] != value[0]) || strings.HasSuffix(value, "\\") {
			return errors.New("expected a single-line password assignment")
		}
		if reset || value == "" {
			continue
		}
		quoted := len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\''
		if quoted {
			value = value[1 : len(value)-1]
		}
		if key == "WEB_PASSWORD_HASH" {
			if !Valid(value) {
				return errors.New("invalid WEB_PASSWORD_HASH")
			}
			encoded = value
		} else if simplePassword.MatchString(value) || (quoted && !strings.ContainsAny(value, "'\\")) {
			plain = []byte(value)
		} else {
			return errors.New("cannot safely parse the old password; use reset-password with the original password")
		}
	}
	if at == -1 {
		return errors.New("missing WEB_PASSWORD_HASH assignment")
	}
	if encoded == "" {
		if plain == nil {
			plain, err = readPassword()
			if err != nil {
				return err
			}
		}
		encoded, err = Hash(plain)
		if err != nil {
			return err
		}
	}
	// Single quotes prevent Compose interpolation of the PHC dollar signs.
	lines[at] = "WEB_PASSWORD_HASH='" + encoded + "'"
	updated := strings.Join(lines, "\n")
	if updated == string(data) {
		return os.Chmod(path, 0600)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".goecs-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.WriteString(f, updated)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
