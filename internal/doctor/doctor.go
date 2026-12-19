package doctor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	reta "github.com/eraygdev/reta-toolkit"
	"github.com/eraygdev/reta-toolkit/internal/adopt"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/clip"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	goModFilename        = "go.mod"
	integrationTimeout   = 5 * time.Second
	mainBinaryImportPath = "github.com/eraygdev/reta-toolkit/cmd/reta"
)

var integratedModules = []string{
	"github.com/eraygdev/reta-system",
	"github.com/eraygdev/reta-export",
	"github.com/eraygdev/reta-apply",
}

type doctorCounter struct {
	ok   int
	warn int
	fail int
}

func (d *doctorCounter) okMsg(msg string) {
	ui.StatusOK(os.Stdout, msg)
	d.ok++
}

func (d *doctorCounter) warnMsg(msg string) {
	ui.StatusWarn(os.Stdout, msg)
	d.warn++
}

func (d *doctorCounter) failMsg(msg string) {
	ui.StatusFail(os.Stdout, msg)
	d.fail++
}

func printHelp() {
	fmt.Println("Usage: reta doctor [--fix]")
	fmt.Println("")
	fmt.Println("  --fix    Automatically repair ~/.reta/lib/base.mk and installation links")
}

func isOnPath(dir string) bool {
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if paths.EqualPath(entry, dir) {
			return true
		}
	}
	return false
}

// EnsureBaseMK writes embedded assets.
func EnsureBaseMK(retaRoot string) error {
	gitDir := filepath.Join(retaRoot, ".git")
	if fsutil.FileExists(gitDir) {
		// Keep git working copy intact.
		return nil
	}
	libDir := filepath.Join(retaRoot, "lib")
	if err := os.MkdirAll(libDir, fsutil.DefaultDirPerm); err != nil {
		return fmt.Errorf("creating %s: %w", libDir, err)
	}
	assets := []struct {
		name    string
		content string
		perm    os.FileMode
	}{
		{"base.mk", reta.BaseMK, fsutil.DefaultFilePerm},
		{"test.sh", reta.TestSH, fsutil.DefaultExecPerm},
		{"check.sh", reta.CheckSH, fsutil.DefaultExecPerm},
	}
	for _, asset := range assets {
		dst := filepath.Join(libDir, asset.name)
		if err := os.WriteFile(dst, []byte(asset.content), asset.perm); err != nil {
			return fmt.Errorf("writing %s: %w", dst, err)
		}
	}
	return nil
}

func runAutoFix(retaRoot string) {
	installSh := filepath.Join(retaRoot, "install.sh")
	if runtime.GOOS != "windows" {
		if _, err := os.Stat(installSh); err == nil {
			fmt.Println("Running installer to repair environment...")
			if exec.Command(installSh).Run() == nil {
				ui.StatusOK(os.Stdout, "Repair completed via install.sh")
			} else {
				ui.StatusErr(os.Stderr, "Repair script encountered issues")
			}
		}
	}
	if err := EnsureBaseMK(retaRoot); err == nil {
		ui.StatusOK(os.Stdout, "Ensured ~/.reta/lib/base.mk")
	} else {
		ui.StatusErr(os.Stderr, fmt.Sprintf("Could not write base.mk: %v", err))
	}
	fmt.Println("")
}

func checkBinaryAndPaths(dc *doctorCounter, retaRoot string) string {
	fmt.Println("Binary & Paths:")
	if exePath, err := os.Executable(); err == nil {
		dc.okMsg(fmt.Sprintf("executable: %s", exePath))
	}
	resolvedBin := ""
	if resolved, err := exec.LookPath("reta"); err == nil {
		dc.okMsg(fmt.Sprintf("reta on PATH (%s)", resolved))
		resolvedBin = resolved
	} else if runtime.GOOS == "windows" {
		localBin := paths.WindowsBinDir()
		if isOnPath(localBin) {
			dc.warnMsg("reta.exe not found in " + localBin)
		} else {
			dc.failMsg("reta is not on PATH")
		}
	} else {
		dc.failMsg("reta is not on PATH (~/.local/bin missing or binary not linked)")
	}

	if runtime.GOOS == "darwin" {
		if exePath, err := os.Executable(); err == nil {
			if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
				exePath = resolved
			}
			qOut, err := exec.Command("xattr", "-p", "com.apple.quarantine", exePath).Output()
			if err == nil && len(strings.TrimSpace(string(qOut))) > 0 {
				dc.warnMsg(fmt.Sprintf("Gatekeeper quarantine active on binary (fix: xattr -d com.apple.quarantine %s)", exePath))
			} else {
				dc.okMsg("Gatekeeper quarantine clear")
			}
		}
	}

	if fi, err := os.Lstat(retaRoot); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			target, linkErr := os.Readlink(retaRoot)
			if _, statErr := os.Stat(retaRoot); statErr == nil && linkErr == nil {
				dc.okMsg(fmt.Sprintf("~/.reta -> %s", target))
			} else {
				dc.failMsg("~/.reta symlink is broken")
			}
		} else if fi.IsDir() {
			dc.okMsg("~/.reta exists")
		}
	} else {
		dc.failMsg("~/.reta missing (run install or reta doctor --fix)")
	}

	for _, asset := range []struct {
		rel  string
		hint string
	}{
		{filepath.Join("lib", "base.mk"), "lib/base.mk missing (run 'reta doctor --fix' if using Makefile)"},
		{filepath.Join("lib", "test.sh"), "lib/test.sh missing (run 'reta doctor --fix')"},
		{filepath.Join("lib", "check.sh"), "lib/check.sh missing (run 'reta doctor --fix')"},
	} {
		if _, err := os.Stat(filepath.Join(retaRoot, asset.rel)); err == nil {
			dc.okMsg(filepath.ToSlash(asset.rel))
		} else {
			dc.warnMsg(asset.hint)
		}
	}
	return resolvedBin
}

func formatBuildModuleLabel(mod *debug.Module) string {
	if mod.Replace != nil {
		if mod.Replace.Version != "" && mod.Replace.Version != "(devel)" {
			return fmt.Sprintf("%s -> %s", mod.Replace.Path, mod.Replace.Version)
		}
		return fmt.Sprintf("%s -> %s", mod.Version, mod.Replace.Path)
	}
	return mod.Version
}

func runParityProbe(binPath string, extraEnv []string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), integrationTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if len(extraEnv) > 0 {
		cmd.Env = append(cmd.Env, extraEnv...)
	}
	return cmd.Run()
}

func checkIntegrations(dc *doctorCounter, retaRoot, retaBin string) {
	fmt.Println("")
	fmt.Println("Integrations:")

	if bi, ok := debug.ReadBuildInfo(); ok {
		depMap := make(map[string]*debug.Module, len(bi.Deps))
		for _, dep := range bi.Deps {
			depMap[dep.Path] = dep
		}
		isMainBinary := bi.Path == mainBinaryImportPath
		for _, modPath := range integratedModules {
			name := filepath.Base(modPath)
			if dep, found := depMap[modPath]; found {
				dc.okMsg(fmt.Sprintf("%s linked (%s)", name, formatBuildModuleLabel(dep)))
			} else if isMainBinary {
				dc.failMsg(fmt.Sprintf("%s missing from binary build info", name))
			}
		}
	}

	resolvedRoot := retaRoot
	if evalRoot, err := filepath.EvalSymlinks(retaRoot); err == nil {
		resolvedRoot = evalRoot
	}
	goModPath := filepath.Join(resolvedRoot, goModFilename)
	if fsutil.FileExists(goModPath) {
		replaces, err := fsutil.ParseLocalGoModReplaces(goModPath)
		if err != nil {
			dc.warnMsg(fmt.Sprintf("could not parse %s: %v", goModPath, err))
		} else {
			for _, rep := range replaces {
				targetDir := rep.TargetPath
				if !filepath.IsAbs(targetDir) {
					targetDir = filepath.Clean(filepath.Join(resolvedRoot, filepath.FromSlash(rep.TargetPath)))
				}
				name := filepath.Base(rep.ModulePath)
				if fsutil.FileExists(filepath.Join(targetDir, goModFilename)) {
					dc.okMsg(fmt.Sprintf("local module %s -> %s", name, rep.TargetPath))
				} else {
					dc.failMsg(fmt.Sprintf("local module %s missing at %s (source rebuilds will fail)", name, targetDir))
				}
			}
		}
	}

	if retaBin == "" {
		return
	}
	parityChecks := []struct {
		label string
		env   []string
		args  []string
	}{
		{"port wrapper parity (reta-system)", nil, []string{"port", "--help"}},
		{"clean wrapper parity (reta-system)", nil, []string{"clean", "--help"}},
		{"export wrapper parity (reta-export)", []string{"RETA_INTERNAL=1"}, []string{"export", "--help"}},
	}
	for _, chk := range parityChecks {
		if err := runParityProbe(retaBin, chk.env, chk.args...); err == nil {
			dc.okMsg(chk.label)
		} else {
			dc.failMsg(fmt.Sprintf("%s failed (run 'reta update --local' or reinstall)", chk.label))
		}
	}
}

func checkShellIntegration(dc *doctorCounter, home string) {
	fmt.Println("")
	fmt.Println("Shell Integration:")
	if runtime.GOOS == "windows" {
		if policyOut, pErr := exec.Command("powershell", "-NoProfile", "-Command", "Get-ExecutionPolicy").Output(); pErr == nil {
			pol := strings.TrimSpace(string(policyOut))
			if strings.EqualFold(pol, "Restricted") {
				dc.warnMsg("PowerShell ExecutionPolicy is Restricted (fix: Set-ExecutionPolicy -Scope CurrentUser RemoteSigned)")
			} else {
				dc.okMsg(fmt.Sprintf("PowerShell ExecutionPolicy (%s)", pol))
			}
		}
		if profileOut, err := exec.Command("powershell", "-NoProfile", "-Command", "echo $PROFILE").Output(); err == nil {
			profPath := strings.TrimSpace(string(profileOut))
			if data, rErr := os.ReadFile(profPath); rErr == nil && (strings.Contains(string(data), "RETA") || strings.Contains(string(data), "function rcd")) {
				dc.okMsg("PowerShell rcd hook configured")
			} else {
				dc.warnMsg("PowerShell rcd hook not configured (add: Invoke-Expression (& reta shell-init powershell | Out-String))")
			}
		}
		return
	}

	if bashComp, err := paths.BashCompletionFile(); err == nil {
		if _, statErr := os.Stat(bashComp); statErr == nil {
			dc.okMsg(fmt.Sprintf("bash completion (%s)", bashComp))
		} else {
			dc.warnMsg("bash completion not linked (run 'reta completion bash')")
		}
	}
	if _, err := exec.LookPath("zsh"); err == nil {
		if zshComp, compErr := paths.ZshCompletionFile(); compErr == nil {
			if _, statErr := os.Stat(zshComp); statErr == nil {
				dc.okMsg(fmt.Sprintf("zsh completion (%s)", zshComp))
			} else {
				dc.warnMsg("zsh completion not linked (run 'reta completion zsh')")
			}
		}
	} else {
		ui.PrintDim(os.Stdout, "zsh not installed (skipped)")
	}

	hasRCDHook := false
	for _, rcName := range []string{".bashrc", ".zshrc"} {
		rcPath := filepath.Join(home, rcName)
		if rcBytes, err := os.ReadFile(rcPath); err == nil {
			content := string(rcBytes)
			if strings.Contains(content, adopt.ManagedStartMarker) || strings.Contains(content, "reta shell-init") {
				dc.okMsg(fmt.Sprintf("rcd hook configured in %s", rcName))
				hasRCDHook = true
			}
		}
	}
	if !hasRCDHook {
		dc.warnMsg("rcd hook not configured in ~/.bashrc or ~/.zshrc")
	}
}

func checkEnvironmentTools(dc *doctorCounter) {
	fmt.Println("")
	fmt.Println("Environment:")
	if _, err := exec.LookPath("make"); err == nil {
		dc.okMsg("make available")
	} else if runtime.GOOS == "windows" {
		dc.warnMsg("make not found (optional on Windows; base.mk targets require GNU make)")
	} else {
		dc.failMsg("make not found (base.mk targets won't work)")
	}

	if _, err := exec.LookPath("git"); err == nil {
		dc.okMsg("git available")
	} else {
		dc.warnMsg("git not found (reta hook / check-secrets git features disabled)")
	}

	if _, err := exec.LookPath("docker"); err == nil {
		dc.okMsg("docker available")
	} else {
		dc.warnMsg("docker not found (make up/down won't work)")
	}

	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("ss"); err == nil {
			dc.okMsg("ss available (reta port)")
		} else if _, err := exec.LookPath("lsof"); err == nil {
			dc.okMsg("lsof available (reta port)")
		} else {
			dc.failMsg("neither ss nor lsof found (reta port won't work)")
		}
	case "darwin":
		if _, err := exec.LookPath("lsof"); err == nil {
			dc.okMsg("lsof available (reta port)")
		} else {
			dc.failMsg("lsof not found (reta port won't work)")
		}
	case "windows":
		if _, err := exec.LookPath("netstat"); err == nil {
			dc.okMsg("netstat available (reta port)")
		} else {
			dc.failMsg("netstat not found (reta port won't work)")
		}
	}

	if clipTool, ok := clip.ClipboardTool(); ok {
		dc.okMsg(fmt.Sprintf("%s available (reta c)", clipTool))
	} else if runtime.GOOS == "linux" {
		dc.warnMsg("no clipboard tool found (install wl-clipboard or xclip for 'reta c')")
	} else {
		dc.warnMsg("clipboard utility not found (reta c)")
	}
}

// Run executes doctor checks.
func Run(args []string) error {
	parser := cli.NewParser()
	var shouldFix bool
	var showHelp bool
	parser.Bool(&shouldFix, "fix", "")
	parser.Bool(&showHelp, "help", "h")

	if _, err := parser.Parse(args); err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	home, err := paths.HomeDir()
	if err != nil {
		return cli.Wrap(1, err, "resolving home directory")
	}
	retaRoot, err := paths.RetaRoot()
	if err != nil {
		return cli.Wrap(1, err, "resolving reta root")
	}

	fmt.Println("reta doctor")
	if shouldFix {
		fmt.Println("Mode: AUTO-FIX enabled")
	}
	fmt.Println("")

	if shouldFix {
		runAutoFix(retaRoot)
	}

	var dc doctorCounter
	resolvedBin := checkBinaryAndPaths(&dc, retaRoot)
	checkIntegrations(&dc, retaRoot, resolvedBin)
	checkShellIntegration(&dc, home)
	checkEnvironmentTools(&dc)

	fmt.Println("")
	fmt.Printf("Summary: %d OK, %d WARN, %d FAIL\n", dc.ok, dc.warn, dc.fail)
	if dc.fail > 0 {
		return cli.Exit(1, "")
	}
	return nil
}
