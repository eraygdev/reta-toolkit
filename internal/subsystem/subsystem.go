package subsystem

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// CompleteFilesDirective asks shell for files.
	CompleteFilesDirective = "__files__"
	// CompleteDirsDirective asks shell for directories.
	CompleteDirsDirective = "__dirs__"
	parityProbeTimeout    = 5 * time.Second
)

// ScaffoldStatus describes template action outcome.
type ScaffoldStatus string

const (
	// ScaffoldCreated marks newly created file.
	ScaffoldCreated ScaffoldStatus = "created"
	// ScaffoldUpdated marks migrated existing file.
	ScaffoldUpdated ScaffoldStatus = "updated"
	// ScaffoldSkipped marks unchanged file.
	ScaffoldSkipped ScaffoldStatus = "skipped"
	// ScaffoldPlanned marks dry-run preview file.
	ScaffoldPlanned ScaffoldStatus = "planned"
)

// DiagnosticStatus classifies doctor check result.
type DiagnosticStatus int

const (
	// StatusOK marks passing health check.
	StatusOK DiagnosticStatus = iota
	// StatusWarn marks non-fatal warning.
	StatusWarn
	// StatusFail marks failing health check.
	StatusFail
	// StatusDim marks informational note.
	StatusDim
)

// DiagnosticSection groups doctor output lines.
type DiagnosticSection int

const (
	// SectionIntegrations targets Integrations section.
	SectionIntegrations DiagnosticSection = iota
	// SectionEnvironment targets Environment section.
	SectionEnvironment
)

// Invocation carries raw subsystem command input.
type Invocation struct {
	Command string
	Args    []string
}

// ScaffoldRequest passes init or update options.
type ScaffoldRequest struct {
	TargetDir string
	IsDryRun  bool
	IsUpdate  bool
}

// ScaffoldFileResult reports one scaffolded file.
type ScaffoldFileResult struct {
	Name    string
	Status  ScaffoldStatus
	Content string
	Detail  string
}

// CompletionRequest holds shell completion state.
type CompletionRequest struct {
	Shell    string
	Words    []string
	Current  string
	Prev     string
	ArgIndex int
}

// DoctorContext provides binary and root paths.
type DoctorContext struct {
	RetaRoot string
	RetaBin  string
}

// Diagnostic represents one subsystem check item.
type Diagnostic struct {
	Section DiagnosticSection
	Status  DiagnosticStatus
	Message string
}

// Descriptor defines zero-knowledge subsystem hooks.
type Descriptor struct {
	Name             string
	Aliases          []string
	Prefixes         []string
	Desc             string
	Group            string
	Order            int
	ModulePath       string
	Hidden           bool
	InternalOnly     bool
	InternalErrorMsg string
	ShouldSkipNotice func(args []string) bool
	Run              func(inv Invocation) error
	Scaffold         func(req ScaffoldRequest) ([]ScaffoldFileResult, error)
	Complete         func(req CompletionRequest) []string
	Diagnose         func(ctx DoctorContext) []Diagnostic
	SetHUD           func(val string)
	WatchIsRunning   func() bool
	WatchStop        func() (isStopped bool, pid int, err error)
	WatchRestartArgs []string
}

// Matches checks name, aliases, and prefixes.
func (d Descriptor) Matches(cmdName string) bool {
	if cmdName == "" {
		return false
	}
	if d.Name == cmdName {
		return true
	}
	for _, alias := range d.Aliases {
		if alias == cmdName {
			return true
		}
	}
	for _, prefix := range d.Prefixes {
		if prefix != "" && strings.HasPrefix(cmdName, prefix) {
			return true
		}
	}
	return false
}

// RunParityProbe executes binary smoke command.
func RunParityProbe(binPath string, extraEnv []string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), parityProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	if len(extraEnv) > 0 {
		cmd.Env = append(cmd.Env, extraEnv...)
	}
	return cmd.Run()
}
