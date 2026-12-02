package cli

import (
	"errors"
	"reflect"
	"testing"
)

func TestExitErrorFormattingAndUnwrap(t *testing.T) {
	baseErr := errors.New("underlying")

	cases := []struct {
		name     string
		err      error
		wantCode int
		wantMsg  string
		wantBase bool
	}{
		{"formatted_exit", Exit(1, "custom %s", "message"), 1, "custom message", false},
		{"wrapped_with_msg", Wrap(2, baseErr, "wrapper error"), 2, "wrapper error", true},
		{"wrapped_without_msg", Wrap(2, baseErr, ""), 2, "underlying", true},
		{"bare_exit_code", Exit(3, ""), 3, "exit code 3", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var exitErr *ExitError
			if !errors.As(tc.err, &exitErr) {
				t.Fatalf("expected ExitError, got %T", tc.err)
			}
			if exitErr.Code != tc.wantCode || exitErr.Error() != tc.wantMsg {
				t.Fatalf("got (code=%d, msg=%q), want (code=%d, msg=%q)", exitErr.Code, exitErr.Error(), tc.wantCode, tc.wantMsg)
			}
			if tc.wantBase && !errors.Is(tc.err, baseErr) {
				t.Fatal("expected errors.Is to match wrapped base error")
			}
		})
	}
}

func TestParserFlagsAndPositional(t *testing.T) {
	cases := []struct {
		name         string
		args         []string
		wantForce    bool
		wantDryRun   bool
		wantOutput   string
		wantIncludes []string
		wantPos      []string
	}{
		{
			name:         "mixed_flags_and_positional",
			args:         []string{"-f", "--output=dist/out.md", "--include", "src/*.go", "--include", "pkg/*.go", "-n", "pos1", "pos2"},
			wantForce:    true,
			wantDryRun:   true,
			wantOutput:   "dist/out.md",
			wantIncludes: []string{"src/*.go", "pkg/*.go"},
			wantPos:      []string{"pos1", "pos2"},
		},
		{
			name:         "double_dash_lone_dash_and_short_slice",
			args:         []string{"-f", "-i", "one", "--include=two", "-", "--", "--unknown", "-z"},
			wantForce:    true,
			wantIncludes: []string{"one", "two"},
			wantPos:      []string{"-", "--unknown", "-z"},
		},
		{
			name:       "empty_string_flag_and_trailing_double_dash",
			args:       []string{"-f", "--output=", "--"},
			wantForce:  true,
			wantOutput: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser()
			var force, dryRun bool
			var output string
			var includes []string

			p.Bool(&force, "force", "f")
			p.Bool(&dryRun, "dry-run", "n")
			p.String(&output, "output", "o")
			p.StringSlice(&includes, "include", "i")

			pos, err := p.Parse(tc.args)
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			if force != tc.wantForce || dryRun != tc.wantDryRun || output != tc.wantOutput {
				t.Fatalf("got (force=%v, dryRun=%v, output=%q), want (%v, %v, %q)", force, dryRun, output, tc.wantForce, tc.wantDryRun, tc.wantOutput)
			}
			if !reflect.DeepEqual(includes, tc.wantIncludes) {
				t.Fatalf("includes = %v, want %v", includes, tc.wantIncludes)
			}
			if !reflect.DeepEqual(pos, tc.wantPos) {
				t.Fatalf("positional = %v, want %v", pos, tc.wantPos)
			}
		})
	}
}

func TestParserErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"unknown_long", []string{"--unknown"}},
		{"unknown_short", []string{"-z"}},
		{"bool_with_value", []string{"--flag=yes"}},
		{"missing_long_string_arg", []string{"--name"}},
		{"missing_short_string_arg", []string{"-n"}},
		{"missing_long_slice_arg", []string{"--item"}},
		{"missing_short_slice_arg", []string{"-i"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser()
			var flag bool
			var val string
			var items []string
			p.Bool(&flag, "flag", "f")
			p.String(&val, "name", "n")
			p.StringSlice(&items, "item", "i")

			_, err := p.Parse(tc.args)
			var exitErr *ExitError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Fatalf("Parse(%v) expected exit code 2, got %v", tc.args, err)
			}
		})
	}
}
