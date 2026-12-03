package cli

import (
	"fmt"
	"strings"
)

// ExitError pairs an exit code.
type ExitError struct {
	Code    int
	Message string
	Err     error
}

func (e *ExitError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

func (e *ExitError) Unwrap() error {
	return e.Err
}

// Exit creates an ExitError.
func Exit(code int, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &ExitError{
		Code:    code,
		Message: msg,
	}
}

// Wrap wraps an ExitError.
func Wrap(code int, err error, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &ExitError{
		Code:    code,
		Message: msg,
		Err:     err,
	}
}

// Parser parses POSIX/GNU CLI flags.
type Parser struct {
	boolFlags   map[string]*bool
	stringFlags map[string]*string
	stringLists map[string]*[]string
	aliases     map[string]string
}

// NewParser creates a Parser.
func NewParser() *Parser {
	return &Parser{
		boolFlags:   make(map[string]*bool),
		stringFlags: make(map[string]*string),
		stringLists: make(map[string]*[]string),
		aliases:     make(map[string]string),
	}
}

// Bool registers a boolean flag.
func (p *Parser) Bool(target *bool, name string, short string) {
	p.boolFlags[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

// String registers a string flag.
func (p *Parser) String(target *string, name string, short string) {
	p.stringFlags[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

// StringSlice registers repeatable string flags.
func (p *Parser) StringSlice(target *[]string, name string, short string) {
	p.stringLists[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

func (p *Parser) assignFlagValue(canonical, label string, inlineVal string, hasValue bool, args []string, idx int) (int, bool, error) {
	if sTarget, ok := p.stringFlags[canonical]; ok {
		if hasValue {
			*sTarget = inlineVal
			return idx, true, nil
		}
		if idx+1 >= len(args) {
			return idx, true, Exit(2, "%s requires an argument", label)
		}
		*sTarget = args[idx+1]
		return idx + 1, true, nil
	}
	if listTarget, ok := p.stringLists[canonical]; ok {
		if hasValue {
			*listTarget = append(*listTarget, inlineVal)
			return idx, true, nil
		}
		if idx+1 >= len(args) {
			return idx, true, Exit(2, "%s requires an argument", label)
		}
		*listTarget = append(*listTarget, args[idx+1])
		return idx + 1, true, nil
	}
	return idx, false, nil
}

func (p *Parser) parseLongFlag(args []string, idx int) (int, error) {
	arg := args[idx]
	name := strings.TrimPrefix(arg, "--")
	inlineVal := ""
	hasValue := false
	if eqIdx := strings.IndexByte(name, '='); eqIdx >= 0 {
		inlineVal = name[eqIdx+1:]
		name = name[:eqIdx]
		hasValue = true
	}

	if bTarget, ok := p.boolFlags[name]; ok {
		if hasValue {
			return idx, Exit(2, "flag --%s does not take a value", name)
		}
		*bTarget = true
		return idx, nil
	}
	nextIdx, isHandled, err := p.assignFlagValue(name, "flag --"+name, inlineVal, hasValue, args, idx)
	if isHandled || err != nil {
		return nextIdx, err
	}
	return idx, Exit(2, "unknown option: %s", arg)
}

func (p *Parser) parseShortFlag(args []string, idx int) (int, error) {
	arg := args[idx]
	short := strings.TrimPrefix(arg, "-")
	canonical, hasAlias := p.aliases[short]
	if !hasAlias {
		canonical = short
	}

	if bTarget, ok := p.boolFlags[canonical]; ok {
		*bTarget = true
		return idx, nil
	}
	nextIdx, isHandled, err := p.assignFlagValue(canonical, "option "+arg, "", false, args, idx)
	if isHandled || err != nil {
		return nextIdx, err
	}
	return idx, Exit(2, "unknown option: %s", arg)
}

// Parse parses flags and positionals.
func (p *Parser) Parse(args []string) ([]string, error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			nextIdx, err := p.parseLongFlag(args, i)
			if err != nil {
				return nil, err
			}
			i = nextIdx
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			nextIdx, err := p.parseShortFlag(args, i)
			if err != nil {
				return nil, err
			}
			i = nextIdx
			continue
		}
		positional = append(positional, arg)
	}
	return positional, nil
}
