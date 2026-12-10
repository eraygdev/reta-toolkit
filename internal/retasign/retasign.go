package retasign

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	// SignFilename names project signature file.
	SignFilename = ".retasign"
	// TemplateVersionPrefix marks template version line.
	TemplateVersionPrefix = "template="
	signatureDigitCount   = 12
	signatureDigitBase    = 10
	maxSemverParts        = 3
)

var signPattern = regexp.MustCompile(`^RETA\*rid([0-9]+)r$`)

// CurrentTemplateVersion returns embedded toolkit version.
func CurrentTemplateVersion() string {
	return normalizeVersion(reta.VersionRaw)
}

func normalizeVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "v")
	trimmed = strings.TrimPrefix(trimmed, "V")
	return trimmed
}

// GenerateSignature creates project signature.
func GenerateSignature() (string, error) {
	var b strings.Builder
	b.Grow(signatureDigitCount)
	digitBase := big.NewInt(signatureDigitBase)
	for i := 0; i < signatureDigitCount; i++ {
		n, err := rand.Int(rand.Reader, digitBase)
		if err != nil {
			return "", fmt.Errorf("generating signature digit: %w", err)
		}
		b.WriteByte('0' + byte(n.Int64()))
	}
	return fmt.Sprintf("RETA*rid%sr", b.String()), nil
}

func readSignContent(projectDir string) string {
	signBytes, err := os.ReadFile(filepath.Join(projectDir, SignFilename))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(string(signBytes), fsutil.UTF8BOM)
}

// ReadSignatureID extracts project ID.
func ReadSignatureID(projectDir string) string {
	content := readSignContent(projectDir)
	for len(content) > 0 {
		nl := strings.IndexByte(content, '\n')
		var raw string
		if nl < 0 {
			raw = content
			content = ""
		} else {
			raw = content[:nl]
			content = content[nl+1:]
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if m := signPattern.FindStringSubmatch(line); len(m) == 2 {
			return "rid" + m[1] + "r"
		}
	}
	return ""
}

// RequireSignature requires valid project signature.
func RequireSignature(projectDir string) error {
	if ReadSignatureID(projectDir) == "" {
		return fmt.Errorf("this project is not initialized with reta. Run 'reta init' first")
	}
	return nil
}

// RequireSignatureForPath requires signature on path.
func RequireSignatureForPath(targetDir string) error {
	if ReadSignatureID(targetDir) != "" {
		return nil
	}
	if cwd, err := os.Getwd(); err == nil {
		absTarget := paths.ResolveAbs(targetDir)
		absCwd := paths.ResolveAbs(cwd)
		if paths.IsWithinDir(absCwd, absTarget, true) {
			if ReadSignatureID(absCwd) != "" {
				return nil
			}
		}
	}
	return fmt.Errorf("this project is not initialized with reta. Run 'reta init' first")
}

// ReadTemplateVersion reads .retasign template version.
func ReadTemplateVersion(projectDir string) string {
	content := readSignContent(projectDir)
	for len(content) > 0 {
		nl := strings.IndexByte(content, '\n')
		var raw string
		if nl < 0 {
			raw = content
			content = ""
		} else {
			raw = content[:nl]
			content = content[nl+1:]
		}
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, TemplateVersionPrefix) {
			return normalizeVersion(strings.TrimPrefix(line, TemplateVersionPrefix))
		}
	}
	return ""
}

func formatSignFileContent(sigID, version string) string {
	sigLine := "RETA*" + sigID
	cleanVer := normalizeVersion(version)
	if cleanVer == "" || cleanVer == "unknown" {
		return sigLine + "\n"
	}
	return fmt.Sprintf("%s\n%s%s\n", sigLine, TemplateVersionPrefix, cleanVer)
}

// WriteSignature writes new .retasign file.
func WriteSignature(projectDir string) (string, error) {
	return WriteSignatureWithVersion(projectDir, CurrentTemplateVersion())
}

// WriteSignatureWithVersion writes versioned .retasign.
func WriteSignatureWithVersion(projectDir, version string) (string, error) {
	sig, err := GenerateSignature()
	if err != nil {
		return "", err
	}
	m := signPattern.FindStringSubmatch(sig)
	if len(m) != 2 {
		return "", fmt.Errorf("invalid generated signature %q", sig)
	}
	sigID := "rid" + m[1] + "r"
	signFile := filepath.Join(projectDir, SignFilename)
	if err := os.WriteFile(signFile, []byte(formatSignFileContent(sigID, version)), fsutil.DefaultFilePerm); err != nil {
		return "", fmt.Errorf("writing %s: %w", signFile, err)
	}
	return sigID, nil
}

// UpdateSignatureVersion updates .retasign template version.
func UpdateSignatureVersion(projectDir, version string) (sigID string, prevVersion string, isChanged bool, err error) {
	cleanVer := normalizeVersion(version)
	existingID := ReadSignatureID(projectDir)
	prevVersion = ReadTemplateVersion(projectDir)

	if existingID != "" && prevVersion == cleanVer && cleanVer != "" {
		return existingID, prevVersion, false, nil
	}

	if existingID == "" {
		sig, genErr := GenerateSignature()
		if genErr != nil {
			return "", prevVersion, false, genErr
		}
		m := signPattern.FindStringSubmatch(sig)
		if len(m) != 2 {
			return "", prevVersion, false, fmt.Errorf("invalid generated signature %q", sig)
		}
		existingID = "rid" + m[1] + "r"
	}

	signFile := filepath.Join(projectDir, SignFilename)
	if wErr := os.WriteFile(signFile, []byte(formatSignFileContent(existingID, cleanVer)), fsutil.DefaultFilePerm); wErr != nil {
		return "", prevVersion, false, fmt.Errorf("updating %s: %w", signFile, wErr)
	}
	return existingID, prevVersion, true, nil
}

type semverParts struct {
	major      int
	minor      int
	patch      int
	prerelease string
	isValid    bool
}

func parseSemver(raw string) semverParts {
	clean := normalizeVersion(raw)
	if clean == "" {
		return semverParts{}
	}
	core, prerelease, _ := strings.Cut(clean, "-")
	fields := strings.Split(core, ".")
	if len(fields) == 0 || len(fields) > maxSemverParts {
		return semverParts{}
	}
	var nums [maxSemverParts]int
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return semverParts{}
		}
		nums[i] = n
	}
	return semverParts{
		major:      nums[0],
		minor:      nums[1],
		patch:      nums[2],
		prerelease: prerelease,
		isValid:    true,
	}
}

// CompareSemver compares semantic version strings.
func CompareSemver(a, b string) int {
	firstVer := parseSemver(a)
	secondVer := parseSemver(b)
	if !firstVer.isValid || !secondVer.isValid {
		firstNorm := normalizeVersion(a)
		secondNorm := normalizeVersion(b)
		if firstNorm < secondNorm {
			return -1
		}
		if firstNorm > secondNorm {
			return 1
		}
		return 0
	}
	for _, pair := range [][2]int{
		{firstVer.major, secondVer.major},
		{firstVer.minor, secondVer.minor},
		{firstVer.patch, secondVer.patch},
	} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	if firstVer.prerelease == secondVer.prerelease {
		return 0
	}
	// Pre-release precedes stable version.
	if firstVer.prerelease != "" && secondVer.prerelease == "" {
		return -1
	}
	if firstVer.prerelease == "" && secondVer.prerelease != "" {
		return 1
	}
	if firstVer.prerelease < secondVer.prerelease {
		return -1
	}
	return 1
}

// CheckTemplateVersion checks outdated template version.
func CheckTemplateVersion(projectDir string) (installedVer string, currentVer string, isOutdated bool) {
	if ReadSignatureID(projectDir) == "" {
		return "", "", false
	}
	currentVer = CurrentTemplateVersion()
	if currentVer == "" || currentVer == "unknown" {
		return "", currentVer, false
	}
	installedVer = ReadTemplateVersion(projectDir)
	if installedVer == "" {
		return "", currentVer, true
	}
	if CompareSemver(installedVer, currentVer) < 0 {
		return installedVer, currentVer, true
	}
	return installedVer, currentVer, false
}

// FormatOutdatedNotice formats template update notice.
func FormatOutdatedNotice(installedVer, currentVer string) string {
	if installedVer == "" {
		return fmt.Sprintf("Note: Project template is outdated (latest: v%s). Run 'reta init --update' to update.", currentVer)
	}
	return fmt.Sprintf("Note: Project template is v%s (latest: v%s). Run 'reta init --update' to update.", installedVer, currentVer)
}

// WarnIfOutdated warns on outdated template.
func WarnIfOutdated(projectDir string) bool {
	installedVer, currentVer, isOutdated := CheckTemplateVersion(projectDir)
	if !isOutdated {
		return false
	}
	ui.PrintDim(os.Stderr, FormatOutdatedNotice(installedVer, currentVer))
	return true
}
