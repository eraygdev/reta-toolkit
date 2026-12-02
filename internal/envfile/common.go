package envfile

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/ui"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

const (
	secretByteLength = 32
	exportPrefix     = "export "
)

type parsedEnv struct {
	Order      []string
	Values     map[string]string
	RawValues  map[string]string
	Quoted     map[string]bool
	Duplicates []string
}

func generateSecret() (string, error) {
	buf := make([]byte, secretByteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func hashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

func isStdinTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func readPasswordPrompt(prompt string) (string, error) {
	fmt.Print(prompt)
	pwBytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", err
	}
	return string(pwBytes), nil
}

func readLinePrompt(prompt string) string {
	fmt.Print(prompt)
	line, err := ui.ReadLine()
	if err != nil && line == "" {
		return ""
	}
	return strings.TrimSpace(line)
}

func splitEnvValue(rawVal string) (val, cleanRaw string, isQuoted bool) {
	rawVal = strings.TrimSpace(rawVal)
	if rawVal == "" {
		return "", "", false
	}
	if q := rawVal[0]; q == '\'' || q == '"' {
		for i := 1; i < len(rawVal); i++ {
			if q == '"' && rawVal[i] == '\\' && i+1 < len(rawVal) {
				i++
				continue
			}
			if rawVal[i] == q {
				after := strings.TrimSpace(rawVal[i+1:])
				if after == "" || strings.HasPrefix(after, "#") {
					return rawVal[1:i], rawVal[:i+1], true
				}
				break
			}
		}
	}

	for i := 0; i < len(rawVal); i++ {
		if rawVal[i] == '#' && (i == 0 || rawVal[i-1] == ' ' || rawVal[i-1] == '\t') {
			clean := strings.TrimSpace(rawVal[:i])
			return clean, clean, false
		}
	}
	return rawVal, rawVal, false
}

func parseEnvFile(path string) (parsedEnv, error) {
	out := parsedEnv{
		Values:    make(map[string]string),
		RawValues: make(map[string]string),
		Quoted:    make(map[string]bool),
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	content := fsutil.NormalizeText(string(data))
	seenDup := make(map[string]bool)
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, exportPrefix) {
			line = strings.TrimLeft(line[len(exportPrefix):], " \t")
		}
		if !strings.Contains(line, "=") {
			continue
		}
		key, rawVal, _ := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		val, cleanRaw, isQuoted := splitEnvValue(rawVal)
		if _, exists := out.Values[key]; exists {
			if !seenDup[key] {
				out.Duplicates = append(out.Duplicates, key)
				seenDup[key] = true
			}
		} else {
			out.Order = append(out.Order, key)
		}
		out.Values[key] = val
		out.RawValues[key] = cleanRaw
		out.Quoted[key] = isQuoted
	}
	return out, nil
}

func resolveEnvMarker(key, marker string, isTTY bool) (resolved, kind string, err error) {
	c := ui.Colors()
	switch marker {
	case "GENERATE_SECRET":
		secret, genErr := generateSecret()
		if genErr != nil {
			return "", "", genErr
		}
		fmt.Printf("  %sgenerated%s %s%s%s\n", c.Green, c.Reset, c.Cyan, key, c.Reset)
		return secret, "secret", nil
	case "AUTO_HASH":
		if !isTTY {
			fmt.Printf("  %sskip%s %s (non-interactive)\n", c.Yellow, c.Reset, key)
			return "", "skip", nil
		}
		pw, pwErr := readPasswordPrompt(fmt.Sprintf("  password for %s: ", key))
		if pwErr != nil || pw == "" {
			fmt.Printf("  %sskip%s %s (empty password)\n", c.Yellow, c.Reset, key)
			return "", "skip", nil
		}
		hashed, hashErr := hashPassword(pw)
		if hashErr != nil {
			return "", "", hashErr
		}
		fmt.Printf("  %shashed%s %s%s%s\n", c.Green, c.Reset, c.Cyan, key, c.Reset)
		return hashed, "hash", nil
	case "":
		userVal := ""
		if isTTY {
			userVal = readLinePrompt(fmt.Sprintf("  %s %s(press Enter to skip)%s: ", key, c.Dim, c.Reset))
		}
		if userVal != "" {
			fmt.Printf("  %sset%s %s%s%s\n", c.Green, c.Reset, c.Cyan, key, c.Reset)
		} else {
			fmt.Printf("  %sskip%s %s\n", c.Yellow, c.Reset, key)
		}
		return userVal, "prompt", nil
	default:
		return marker, "", nil
	}
}

func writePrivateFile(path, content string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}
