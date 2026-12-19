package clip

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	libexport "github.com/eraygdev/reta-export"
	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/fsutil"
	"github.com/eraygdev/reta-toolkit/internal/paths"
	"github.com/eraygdev/reta-toolkit/internal/retasign"
	"github.com/eraygdev/reta-toolkit/internal/ui"
	"golang.org/x/term"
)

const (
	// PromptsFilename stores saved prompts.
	PromptsFilename = paths.PromptsFilename
	// KindText marks inline text prompts.
	KindText = "text"
	// KindFile marks file-backed prompts.
	KindFile = "file"
	// MaxPromptNameLength limits prompt name length.
	MaxPromptNameLength = 12
	// MaxPromptFileBytes limits prompt file size.
	MaxPromptFileBytes     = 10 * fsutil.BytesPerMB
	nameColumnWidth        = 12
	minDisplayWidth        = 16
	previewMaxRunes        = 48
	exportListPreviewLimit = 5
	ellipsisLen            = 3
	numberedRowPrefixWidth = 6
	plainRowPrefixWidth    = 2
	columnGapWidth         = 2
)

var reservedNames = map[string]bool{
	"set":     true,
	"list":    true,
	"ls":      true,
	"show":    true,
	"get":     true,
	"desc":    true,
	"order":   true,
	"rm":      true,
	"remove":  true,
	"delete":  true,
	"export":  true,
	"exports": true,
	"help":    true,
}

var (
	clipboardRead       = readSystemClipboard
	clipboardWrite      = writeSystemClipboard
	clipboardWriteFiles = writeSystemClipboardFiles
)

// ReadSystemClipboard reads clipboard text.
func ReadSystemClipboard() (string, error) {
	return clipboardRead()
}

var terminalWidth = func() int {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		return 0
	}
	return width
}

// PromptEntry stores text or file.
type PromptEntry struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Desc  string `json:"desc,omitempty"`
	Order int    `json:"order,omitempty"`
}

type promptStore struct {
	Prompts map[string]PromptEntry `json:"prompts"`
}

type setOptions struct {
	name     string
	kind     string
	value    string
	filePath string
	useStdin bool
	desc     string
	hasDesc  bool
	order    int
	hasOrder bool
	metaOnly bool
}

func printHelp() {
	c := ui.Colors()
	fmt.Printf("%sreta c%s — save and copy reusable prompts or file contents to clipboard\n", c.Bold, c.Reset)
	fmt.Println("")
	fmt.Println("Usage:")
	fmt.Println("  reta c                         Interactive prompt selector (use -v for file paths)")
	fmt.Println("  reta c <name>                  Copy saved prompt or live file content to clipboard")
	fmt.Println("  reta c --file <path>           Copy a file directly to clipboard without saving")
	fmt.Println("  reta c set <name>=<text>       Save an inline prompt (e.g. reta c set \"test\"=\"...\")")
	fmt.Println("  reta c set <name> <text>       Save an inline prompt")
	fmt.Println("  reta c set <name> --file PATH  Bind prompt to a file path (reads live content on copy)")
	fmt.Println("  reta c set <name> --stdin      Read multi-line prompt from stdin (or use '-' as text)")
	fmt.Println("  reta c desc                    List prompts showing only names and descriptions")
	fmt.Println("  reta c desc <name> [TEXT]      View, set, or clear (\"\") a prompt description")
	fmt.Println("  reta c order                   List prompts showing display priority numbers")
	fmt.Println("  reta c order <name> [N]        View, set (>=1), or clear (0/\"\") prompt order")
	fmt.Println("  reta c list [-v]               List saved prompts (-v shows types and paths)")
	fmt.Println("  reta c show <name>             Print prompt content to stdout without copying")
	fmt.Println("  reta c rm <name>               Delete a saved prompt")
	fmt.Println("  reta c export [-t|--text]      Copy project_export.md as a file (or text with -t)")
	fmt.Println("  reta c exports                 Copy all files in exports/ as separate clipboard files")
	fmt.Println("")
	fmt.Printf("Notes:\n  Prompt names may be at most %d characters long.\n", MaxPromptNameLength)
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -f, --file PATH   Read content from file path")
	fmt.Println("  -d, --desc TEXT   Optional short description (with set)")
	fmt.Println("  -o, --order N     Display priority >= 1, or 0/\"\" to clear (with set)")
	fmt.Println("  -t, --text        Copy text content instead of file object (with export)")
	fmt.Println("  -v, --verbose     Show types and file paths/previews beneath descriptions")
	fmt.Println("      --stdin       Read prompt text from standard input")
	fmt.Println("  -h, --help        Show this help message")
}

func storeFilePath() (string, error) {
	return paths.PromptsFile()
}

func loadStore() (promptStore, error) {
	store := promptStore{Prompts: make(map[string]PromptEntry)}
	path, err := storeFilePath()
	if err != nil {
		return store, err
	}
	rawBytes, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return store, fmt.Errorf("reading %s: %w", path, err)
	}
	if len(bytes.TrimSpace(rawBytes)) == 0 {
		return store, nil
	}
	if err := json.Unmarshal(rawBytes, &store); err != nil {
		return store, fmt.Errorf("parsing %s: %w", path, err)
	}
	if store.Prompts == nil {
		store.Prompts = make(map[string]PromptEntry)
	}
	return store, nil
}

func saveStore(store promptStore) error {
	path, err := storeFilePath()
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding prompts: %w", err)
	}
	encoded = append(encoded, '\n')
	return fsutil.WritePrivateFile(path, encoded)
}

func validatePromptName(rawName string) (string, error) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return "", fmt.Errorf("prompt name cannot be empty")
	}
	if reservedNames[name] {
		return "", fmt.Errorf("'%s' is a reserved subcommand name", name)
	}
	if strings.HasPrefix(name, "-") {
		return "", fmt.Errorf("prompt name cannot start with '-'")
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("prompt name '%s' cannot contain whitespace", name)
		}
	}
	if runeLen := utf8.RuneCountInString(name); runeLen > MaxPromptNameLength {
		return "", fmt.Errorf("prompt name '%s' is too long (%d chars; max %d)", name, runeLen, MaxPromptNameLength)
	}
	return name, nil
}

func readPromptFile(rawPath string) (string, string, error) {
	expanded := paths.ExpandTilde(rawPath)
	absPath, err := filepath.Abs(expanded)
	if err != nil {
		absPath = expanded
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", absPath, fmt.Errorf("cannot access %s: %w", absPath, err)
	}
	if info.IsDir() {
		return "", absPath, fmt.Errorf("path is a directory: %s", absPath)
	}
	if info.Size() > MaxPromptFileBytes {
		return "", absPath, fmt.Errorf("file %s exceeds max size (%d MB)", absPath, MaxPromptFileBytes/fsutil.BytesPerMB)
	}
	rawBytes, err := os.ReadFile(absPath)
	if err != nil {
		return "", absPath, fmt.Errorf("reading %s: %w", absPath, err)
	}
	if fsutil.IsBinaryBytes(rawBytes) {
		return "", absPath, fmt.Errorf("cannot copy binary file %s", absPath)
	}
	content := string(rawBytes)
	if content == "" {
		return "", absPath, fmt.Errorf("file %s is empty", absPath)
	}
	return content, absPath, nil
}

func resolveEntryContent(entry PromptEntry) (string, error) {
	if entry.Kind == KindFile {
		content, _, err := readPromptFile(entry.Value)
		return content, err
	}
	return entry.Value, nil
}

func sortedNames(store promptStore) []string {
	names := make([]string, 0, len(store.Prompts))
	for name := range store.Prompts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		oi := store.Prompts[names[i]].Order
		oj := store.Prompts[names[j]].Order
		// Ordered prompts precede unordered ones.
		if (oi > 0) != (oj > 0) {
			return oi > 0
		}
		if oi != oj {
			return oi < oj
		}
		return names[i] < names[j]
	})
	return names
}

func parseOrderValue(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return 0, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid order '%s' (must be integer >= 1, or 0/\"\" to clear)", raw)
	}
	return n, nil
}

func truncateRunes(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	if maxRunes <= ellipsisLen {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-ellipsisLen]) + "..."
}

func normalizeSingleLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func formatPreview(entry PromptEntry) string {
	if entry.Kind == KindFile {
		return paths.DisplayPath(entry.Value)
	}
	return truncateRunes(normalizeSingleLine(entry.Value), previewMaxRunes)
}

func fitFieldToTerminal(text string, prefixWidth, termWidth int) string {
	if termWidth <= 0 {
		return text
	}
	avail := termWidth - prefixWidth - 1
	if avail < minDisplayWidth {
		avail = minDisplayWidth
	}
	return truncateRunes(text, avail)
}

func hasStringFlag(args []string, longName, shortName string) bool {
	longPrefix := "--" + longName + "="
	longExact := "--" + longName
	shortExact := "-" + shortName
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == longExact || strings.HasPrefix(arg, longPrefix) || (shortName != "" && arg == shortExact) {
			return true
		}
	}
	return false
}

func parseSetArgs(args []string) (setOptions, bool, error) {
	parser := cli.NewParser()
	var fileFlag string
	var descFlag string
	var orderFlag string
	var useStdin bool
	var showHelp bool

	parser.String(&fileFlag, "file", "f")
	parser.String(&descFlag, "desc", "d")
	parser.String(&orderFlag, "order", "o")
	parser.Bool(&useStdin, "stdin", "")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return setOptions{}, false, err
	}
	if showHelp {
		return setOptions{}, true, nil
	}
	if len(pos) == 0 {
		return setOptions{}, false, cli.Exit(2, "usage: reta c set <name>=<text> | reta c set <name> --file <path>")
	}

	rawFirst := pos[0]
	rawName := rawFirst
	inlineVal := ""
	hasInlineEqual := false

	if eqIdx := strings.IndexByte(rawFirst, '='); eqIdx >= 0 {
		rawName = rawFirst[:eqIdx]
		inlineVal = rawFirst[eqIdx+1:]
		hasInlineEqual = true
	}

	name, err := validatePromptName(rawName)
	if err != nil {
		return setOptions{}, false, cli.Exit(2, "%s", err.Error())
	}

	if hasInlineEqual && len(pos) > 1 {
		return setOptions{}, false, cli.Exit(2, "unexpected argument after '%s=...': %s", name, pos[1])
	}

	hasExtraText := len(pos) > 1
	extraText := ""
	if hasExtraText {
		if len(pos) == 2 && pos[1] == "-" {
			useStdin = true
		} else {
			extraText = strings.Join(pos[1:], " ")
		}
	}

	hasFile := strings.TrimSpace(fileFlag) != ""
	if hasFile && useStdin {
		return setOptions{}, false, cli.Exit(2, "cannot use --file and --stdin together")
	}
	if hasFile && (hasInlineEqual || hasExtraText) {
		return setOptions{}, false, cli.Exit(2, "cannot combine --file with inline prompt text")
	}
	if useStdin && hasInlineEqual {
		return setOptions{}, false, cli.Exit(2, "cannot combine --stdin with '<name>=<text>'")
	}

	hasDesc := hasStringFlag(args, "desc", "d")
	cleanDesc := normalizeSingleLine(descFlag)
	hasOrder := hasStringFlag(args, "order", "o")
	orderVal := 0
	if hasOrder {
		parsedOrder, orderErr := parseOrderValue(orderFlag)
		if orderErr != nil {
			return setOptions{}, false, cli.Exit(2, "%s", orderErr.Error())
		}
		orderVal = parsedOrder
	}

	if hasFile {
		expanded := paths.ExpandTilde(fileFlag)
		absPath, absErr := filepath.Abs(expanded)
		if absErr != nil {
			return setOptions{}, false, cli.Exit(2, "invalid path '%s': %v", fileFlag, absErr)
		}
		if info, statErr := os.Stat(absPath); statErr == nil && info.IsDir() {
			return setOptions{}, false, cli.Exit(2, "invalid path '%s' (path is a directory)", fileFlag)
		}
		return setOptions{name: name, kind: KindFile, filePath: absPath, desc: cleanDesc, hasDesc: hasDesc, order: orderVal, hasOrder: hasOrder}, false, nil
	}

	if useStdin {
		stdinBytes, readErr := io.ReadAll(os.Stdin)
		if readErr != nil {
			return setOptions{}, false, cli.Wrap(1, readErr, "reading stdin")
		}
		value := strings.TrimRight(string(stdinBytes), "\r\n")
		if value == "" {
			return setOptions{}, false, cli.Exit(2, "stdin prompt text is empty")
		}
		return setOptions{name: name, kind: KindText, value: value, desc: cleanDesc, hasDesc: hasDesc, order: orderVal, hasOrder: hasOrder}, false, nil
	}

	if !hasInlineEqual && !hasExtraText {
		if hasDesc || hasOrder {
			return setOptions{name: name, desc: cleanDesc, hasDesc: hasDesc, order: orderVal, hasOrder: hasOrder, metaOnly: true}, false, nil
		}
		return setOptions{}, false, cli.Exit(2, "prompt text cannot be empty (use --file or --stdin)")
	}

	value := inlineVal
	if hasExtraText {
		value = extraText
	}
	if value == "" {
		return setOptions{}, false, cli.Exit(2, "prompt text cannot be empty (use --file or --stdin)")
	}
	return setOptions{name: name, kind: KindText, value: value, desc: cleanDesc, hasDesc: hasDesc, order: orderVal, hasOrder: hasOrder}, false, nil
}

func runSet(args []string) error {
	opts, showHelp, err := parseSetArgs(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}

	prev, didExist := store.Prompts[opts.name]
	if opts.metaOnly {
		if !didExist {
			return cli.Exit(1, "prompt '%s' not found (provide prompt text, --file, or --stdin to create it)", opts.name)
		}
		if opts.hasDesc {
			prev.Desc = opts.desc
		}
		if opts.hasOrder {
			prev.Order = opts.order
		}
		store.Prompts[opts.name] = prev
		if saveErr := saveStore(store); saveErr != nil {
			return cli.Wrap(1, saveErr, "saving prompt %q", opts.name)
		}
		if opts.hasDesc {
			if opts.desc == "" {
				ui.StatusOK(os.Stdout, fmt.Sprintf("cleared description for '%s'", opts.name))
			} else {
				ui.StatusOK(os.Stdout, fmt.Sprintf("updated description for '%s'", opts.name))
			}
		}
		if opts.hasOrder {
			if opts.order == 0 {
				ui.StatusOK(os.Stdout, fmt.Sprintf("cleared order for '%s'", opts.name))
			} else {
				ui.StatusOK(os.Stdout, fmt.Sprintf("set order for '%s' to %d", opts.name, opts.order))
			}
		}
		return nil
	}
	desc := prev.Desc
	if opts.hasDesc {
		desc = opts.desc
	}
	order := prev.Order
	if opts.hasOrder {
		order = opts.order
	}
	verb := "saved"
	if didExist {
		verb = "updated"
	}

	if opts.kind == KindFile {
		store.Prompts[opts.name] = PromptEntry{Kind: KindFile, Value: opts.filePath, Desc: desc, Order: order}
		if saveErr := saveStore(store); saveErr != nil {
			return cli.Wrap(1, saveErr, "saving prompt %q", opts.name)
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s '%s' -> %s", verb, opts.name, paths.DisplayPath(opts.filePath)))
		if _, statErr := os.Stat(opts.filePath); statErr != nil {
			ui.StatusWarn(os.Stdout, fmt.Sprintf("File not found yet: %s", opts.filePath))
		}
	} else {
		store.Prompts[opts.name] = PromptEntry{Kind: KindText, Value: opts.value, Desc: desc, Order: order}
		if saveErr := saveStore(store); saveErr != nil {
			return cli.Wrap(1, saveErr, "saving prompt %q", opts.name)
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("%s '%s' (%d chars)", verb, opts.name, len([]rune(opts.value))))
	}

	ui.NextSteps([]string{fmt.Sprintf("reta c %s    Copy prompt to clipboard", opts.name)})
	return nil
}

func resolveColumnWidth(store promptStore) int {
	colWidth := nameColumnWidth
	for name := range store.Prompts {
		if w := utf8.RuneCountInString(name); w > colWidth {
			colWidth = w
		}
	}
	return colWidth
}

func printPromptTable(store promptStore, isNumbered, isVerbose bool) {
	palette := ui.Colors()
	names := sortedNames(store)
	colWidth := resolveColumnWidth(store)
	termW := terminalWidth()

	prefixWidth := plainRowPrefixWidth
	if isNumbered {
		prefixWidth = numberedRowPrefixWidth
	}
	detailIndent := prefixWidth + colWidth + columnGapWidth

	for idx, name := range names {
		entry := store.Prompts[name]
		primaryText := entry.Desc
		isDimPrimary := false
		if primaryText == "" {
			if isVerbose {
				primaryText = "(no description)"
			} else {
				primaryText = formatPreview(entry)
			}
			isDimPrimary = true
		}

		fittedPrimary := fitFieldToTerminal(primaryText, detailIndent, termW)
		rowPrefix := fmt.Sprintf("  %s%-*s%s", palette.Cyan, colWidth, name, palette.Reset)
		if isNumbered {
			rowPrefix = fmt.Sprintf("  %s%2d)%s %s%-*s%s", palette.Cyan, idx+1, palette.Reset, palette.Bold, colWidth, name, palette.Reset)
		}
		if isDimPrimary {
			fmt.Printf("%s  %s%s%s\n", rowPrefix, palette.Dim, fittedPrimary, palette.Reset)
		} else {
			fmt.Printf("%s  %s\n", rowPrefix, fittedPrimary)
		}

		if isVerbose {
			tag := "text"
			if entry.Kind == KindFile {
				tag = "file"
			}
			if entry.Order > 0 {
				tag = fmt.Sprintf("%s #%d", tag, entry.Order)
			}
			detail := fmt.Sprintf("[%s] %s", tag, formatPreview(entry))
			fittedDetail := fitFieldToTerminal(detail, detailIndent, termW)
			fmt.Printf("%s%s%s%s\n", strings.Repeat(" ", detailIndent), palette.Dim, fittedDetail, palette.Reset)
			if idx < len(names)-1 {
				fmt.Println("")
			}
		}
	}
}

func listPromptDescriptions(store promptStore) {
	palette := ui.Colors()
	if len(store.Prompts) == 0 {
		ui.PrintDim(os.Stdout, "No saved prompts. Run 'reta c set <name>=<text>' or 'reta c set <name> --file <path>'.")
		return
	}
	colWidth := resolveColumnWidth(store)
	termW := terminalWidth()
	prefixWidth := plainRowPrefixWidth + colWidth + columnGapWidth

	fmt.Printf("%sPrompt descriptions (%d):%s\n", palette.Bold, len(store.Prompts), palette.Reset)
	for _, name := range sortedNames(store) {
		desc := store.Prompts[name].Desc
		if desc == "" {
			fmt.Printf("  %s%-*s%s  %s(no description)%s\n", palette.Cyan, colWidth, name, palette.Reset, palette.Dim, palette.Reset)
			continue
		}
		fitted := fitFieldToTerminal(desc, prefixWidth, termW)
		fmt.Printf("  %s%-*s%s  %s\n", palette.Cyan, colWidth, name, palette.Reset, fitted)
	}
}

func runDesc(args []string) error {
	parser := cli.NewParser()
	var showHelp bool
	parser.Bool(&showHelp, "help", "h")
	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}

	if len(pos) == 0 {
		listPromptDescriptions(store)
		return nil
	}

	rawFirst := pos[0]
	rawName := rawFirst
	inlineDesc := ""
	hasInlineEqual := false
	if eqIdx := strings.IndexByte(rawFirst, '='); eqIdx >= 0 {
		rawName = rawFirst[:eqIdx]
		inlineDesc = rawFirst[eqIdx+1:]
		hasInlineEqual = true
	}

	name := strings.TrimSpace(rawName)
	entry, ok := store.Prompts[name]
	if !ok {
		return cli.Exit(1, "prompt '%s' not found (create it first with 'reta c set')", name)
	}

	if !hasInlineEqual && len(pos) == 1 {
		if entry.Desc == "" {
			ui.PrintDim(os.Stdout, fmt.Sprintf("%s: (no description)", name))
		} else {
			fmt.Println(entry.Desc)
		}
		return nil
	}

	if hasInlineEqual && len(pos) > 1 {
		return cli.Exit(2, "unexpected argument after '%s=...': %s", name, pos[1])
	}

	newDesc := inlineDesc
	if !hasInlineEqual {
		newDesc = strings.Join(pos[1:], " ")
	}
	entry.Desc = normalizeSingleLine(newDesc)
	store.Prompts[name] = entry
	if saveErr := saveStore(store); saveErr != nil {
		return cli.Wrap(1, saveErr, "saving prompt %q", name)
	}

	if entry.Desc == "" {
		ui.StatusOK(os.Stdout, fmt.Sprintf("cleared description for '%s'", name))
	} else {
		ui.StatusOK(os.Stdout, fmt.Sprintf("updated description for '%s'", name))
	}
	return nil
}

func listPromptOrders(store promptStore) {
	palette := ui.Colors()
	if len(store.Prompts) == 0 {
		ui.PrintDim(os.Stdout, "No saved prompts. Run 'reta c set <name>=<text>' or 'reta c set <name> --file <path>'.")
		return
	}
	colWidth := resolveColumnWidth(store)
	fmt.Printf("%sPrompt order (%d):%s\n", palette.Bold, len(store.Prompts), palette.Reset)
	for _, name := range sortedNames(store) {
		order := store.Prompts[name].Order
		if order <= 0 {
			fmt.Printf("  %s%-*s%s  %s(unset)%s\n", palette.Cyan, colWidth, name, palette.Reset, palette.Dim, palette.Reset)
			continue
		}
		fmt.Printf("  %s%-*s%s  %d\n", palette.Cyan, colWidth, name, palette.Reset, order)
	}
}

func runOrder(args []string) error {
	parser := cli.NewParser()
	var showHelp bool
	parser.Bool(&showHelp, "help", "h")
	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}

	if len(pos) == 0 {
		listPromptOrders(store)
		return nil
	}

	rawFirst := pos[0]
	rawName := rawFirst
	inlineOrder := ""
	hasInlineEqual := false
	if eqIdx := strings.IndexByte(rawFirst, '='); eqIdx >= 0 {
		rawName = rawFirst[:eqIdx]
		inlineOrder = rawFirst[eqIdx+1:]
		hasInlineEqual = true
	}

	name := strings.TrimSpace(rawName)
	entry, ok := store.Prompts[name]
	if !ok {
		return cli.Exit(1, "prompt '%s' not found (create it first with 'reta c set')", name)
	}

	if !hasInlineEqual && len(pos) == 1 {
		if entry.Order <= 0 {
			ui.PrintDim(os.Stdout, fmt.Sprintf("%s: (no order)", name))
		} else {
			fmt.Println(entry.Order)
		}
		return nil
	}

	if hasInlineEqual && len(pos) > 1 {
		return cli.Exit(2, "unexpected argument after '%s=...': %s", name, pos[1])
	}
	if !hasInlineEqual && len(pos) > 2 {
		return cli.Exit(2, "unexpected argument: %s", pos[2])
	}

	rawOrder := inlineOrder
	if !hasInlineEqual {
		rawOrder = pos[1]
	}
	orderVal, orderErr := parseOrderValue(rawOrder)
	if orderErr != nil {
		return cli.Exit(2, "%s", orderErr.Error())
	}

	entry.Order = orderVal
	store.Prompts[name] = entry
	if saveErr := saveStore(store); saveErr != nil {
		return cli.Wrap(1, saveErr, "saving prompt %q", name)
	}

	if entry.Order == 0 {
		ui.StatusOK(os.Stdout, fmt.Sprintf("cleared order for '%s'", name))
	} else {
		ui.StatusOK(os.Stdout, fmt.Sprintf("set order for '%s' to %d", name, entry.Order))
	}
	return nil
}

func runList(args []string) error {
	parser := cli.NewParser()
	var verbose bool
	var showHelp bool
	parser.Bool(&verbose, "verbose", "v")
	parser.Bool(&showHelp, "help", "h")
	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}
	if len(store.Prompts) == 0 {
		ui.PrintDim(os.Stdout, "No saved prompts. Run 'reta c set <name>=<text>' or 'reta c set <name> --file <path>'.")
		return nil
	}

	palette := ui.Colors()
	fmt.Printf("%sSaved prompts (%d):%s\n", palette.Bold, len(store.Prompts), palette.Reset)
	printPromptTable(store, false, verbose)
	ui.NextSteps([]string{"reta c <name>    Copy prompt to clipboard"})
	return nil
}

func runShow(args []string) error {
	parser := cli.NewParser()
	var shouldShowHelp bool
	parser.Bool(&shouldShowHelp, "help", "h")
	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if shouldShowHelp {
		printHelp()
		return nil
	}
	if len(pos) != 1 {
		return cli.Exit(2, "usage: reta c show <name>")
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}
	entry, ok := store.Prompts[pos[0]]
	if !ok {
		return cli.Exit(1, "prompt '%s' not found", pos[0])
	}
	content, err := resolveEntryContent(entry)
	if err != nil {
		return cli.Exit(1, "%s", err.Error())
	}
	fmt.Print(content)
	if !strings.HasSuffix(content, "\n") {
		fmt.Println("")
	}
	return nil
}

func runRemove(args []string) error {
	parser := cli.NewParser()
	var showHelp bool
	parser.Bool(&showHelp, "help", "h")
	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if len(pos) != 1 {
		return cli.Exit(2, "usage: reta c rm <name>")
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}
	if _, ok := store.Prompts[pos[0]]; !ok {
		return cli.Exit(1, "prompt '%s' not found", pos[0])
	}
	delete(store.Prompts, pos[0])
	if saveErr := saveStore(store); saveErr != nil {
		return cli.Wrap(1, saveErr, "saving prompts after removing %q", pos[0])
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("removed '%s'", pos[0]))
	return nil
}

func copyNamedPrompt(name string, store promptStore) error {
	entry, ok := store.Prompts[name]
	if !ok {
		return cli.Exit(1, "prompt '%s' not found (run 'reta c list' to see saved prompts)", name)
	}
	content, err := resolveEntryContent(entry)
	if err != nil {
		return cli.Exit(1, "%s", err.Error())
	}
	if err := clipboardWrite(content); err != nil {
		return cli.Exit(1, "clipboard error: %v", err)
	}
	charCount := len([]rune(content))
	if entry.Kind == KindFile {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Copied '%s' from %s (%d chars) to clipboard", name, paths.DisplayPath(entry.Value), charCount))
	} else {
		ui.StatusOK(os.Stdout, fmt.Sprintf("Copied '%s' (%d chars) to clipboard", name, charCount))
	}
	return nil
}

func runInteractive(isVerbose bool) error {
	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}
	if len(store.Prompts) == 0 {
		ui.PrintDim(os.Stdout, "No saved prompts. Run 'reta c set <name>=<text>' or 'reta c set <name> --file <path>'.")
		return nil
	}

	c := ui.Colors()
	names := sortedNames(store)
	fmt.Printf("%sSaved prompts:%s\n", c.Bold, c.Reset)
	printPromptTable(store, true, isVerbose)
	fmt.Printf("\n%sSelect (1-%d, or q):%s ", c.Bold, len(names), c.Reset)

	choice, readErr := ui.ReadLine()
	if readErr != nil && choice == "" {
		fmt.Println("")
		return nil
	}
	choice = strings.TrimSpace(choice)
	if choice == "" || strings.EqualFold(choice, "q") {
		return nil
	}
	if idx, err := strconv.Atoi(choice); err == nil && idx >= 1 && idx <= len(names) {
		return copyNamedPrompt(names[idx-1], store)
	}
	if _, ok := store.Prompts[choice]; ok {
		return copyNamedPrompt(choice, store)
	}
	return cli.Exit(1, "invalid selection '%s'", choice)
}

func copyOneOffFile(rawPath string) error {
	content, absPath, err := readPromptFile(rawPath)
	if err != nil {
		return cli.Exit(1, "%s", err.Error())
	}
	if err := clipboardWrite(content); err != nil {
		return cli.Exit(1, "clipboard error: %v", err)
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("Copied %s (%d chars) to clipboard", paths.DisplayPath(absPath), len([]rune(content))))
	return nil
}

// CopyFileTo copies a file object to system clipboard.
func CopyFileTo(w io.Writer, rawPath string) error {
	if strings.TrimSpace(rawPath) == "" {
		return fmt.Errorf("export file path is empty")
	}
	expanded := paths.ExpandTilde(rawPath)
	absPath, err := filepath.Abs(expanded)
	if err != nil {
		absPath = expanded
	}
	if !fsutil.IsRegularFile(absPath) {
		return fmt.Errorf("export file not found: %s", paths.DisplayPath(absPath))
	}
	if err := clipboardWriteFiles([]string{absPath}); err != nil {
		return fmt.Errorf("clipboard error: %w", err)
	}
	if w != nil {
		ui.StatusOK(w, fmt.Sprintf("Copied file %s to clipboard", paths.DisplayPath(absPath)))
	}
	return nil
}

func resolveExportFilePath(explicitFile string) (string, error) {
	if strings.TrimSpace(explicitFile) != "" {
		expanded := paths.ExpandTilde(explicitFile)
		absPath, err := filepath.Abs(expanded)
		if err != nil {
			absPath = expanded
		}
		if !fsutil.IsRegularFile(absPath) {
			return "", fmt.Errorf("export file not found: %s (run 'make export' first)", paths.DisplayPath(absPath))
		}
		return absPath, nil
	}

	for _, candidate := range []string{
		libexport.LatestExportPath(".", ""),
		libexport.LatestExportPath(".", "."),
	} {
		absPath, err := filepath.Abs(candidate)
		if err != nil {
			absPath = candidate
		}
		if fsutil.IsRegularFile(absPath) {
			return absPath, nil
		}
	}
	return "", fmt.Errorf("no export file found (run 'make export' first)")
}

func runCopyExport(args []string) error {
	parser := cli.NewParser()
	var fileFlag string
	var textMode bool
	var showHelp bool
	parser.String(&fileFlag, "file", "f")
	parser.Bool(&textMode, "text", "t")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}
	if err := retasign.RequireSignature("."); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	absPath, err := resolveExportFilePath(fileFlag)
	if err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	if textMode {
		content, resolvedPath, readErr := readPromptFile(absPath)
		if readErr != nil {
			return cli.Exit(1, "%s", readErr.Error())
		}
		if err := clipboardWrite(content); err != nil {
			return cli.Exit(1, "clipboard error: %v", err)
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("Copied %s text (%d chars) to clipboard", paths.DisplayPath(resolvedPath), len([]rune(content))))
		return nil
	}

	if err := clipboardWriteFiles([]string{absPath}); err != nil {
		return cli.Exit(1, "clipboard error: %v", err)
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("Copied file %s to clipboard", paths.DisplayPath(absPath)))
	return nil
}

func collectExportFiles(exportsDir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(exportsDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if fsutil.IsOSJunkFile(d.Name()) {
			return nil
		}
		absPath, absErr := filepath.Abs(p)
		if absErr != nil {
			absPath = p
		}
		files = append(files, absPath)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func runCopyExports(args []string) error {
	parser := cli.NewParser()
	var showHelp bool
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}
	if len(pos) > 0 {
		return cli.Exit(2, "unexpected argument: %s", pos[0])
	}
	if err := retasign.RequireSignature("."); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}

	rawExportsDir := libexport.ExportsDir(".", "")
	exportsDir, err := filepath.Abs(rawExportsDir)
	if err != nil {
		exportsDir = rawExportsDir
	}
	if !fsutil.IsDir(exportsDir) {
		return cli.Exit(1, "exports/ directory not found (run 'make export' first)")
	}

	files, err := collectExportFiles(exportsDir)
	if err != nil {
		return cli.Wrap(1, err, "scanning exports/")
	}
	if len(files) == 0 {
		return cli.Exit(1, "exports/ is empty (run 'make export' first)")
	}

	if err := clipboardWriteFiles(files); err != nil {
		return cli.Exit(1, "clipboard error: %v", err)
	}

	ui.StatusOK(os.Stdout, fmt.Sprintf("Copied %d file(s) from exports/ to clipboard", len(files)))
	limit := len(files)
	if limit > exportListPreviewLimit {
		limit = exportListPreviewLimit
	}
	for _, f := range files[:limit] {
		rel, relErr := filepath.Rel(exportsDir, f)
		if relErr != nil {
			rel = filepath.Base(f)
		}
		ui.PrintDim(os.Stdout, filepath.ToSlash(rel))
	}
	if len(files) > limit {
		ui.PrintDim(os.Stdout, fmt.Sprintf("... and %d more", len(files)-limit))
	}
	return nil
}

// Run manages saved prompts.
func Run(args []string) error {
	if len(args) == 0 {
		return runInteractive(false)
	}

	switch args[0] {
	case "help", "--help", "-h":
		printHelp()
		return nil
	case "set":
		return runSet(args[1:])
	case "desc":
		return runDesc(args[1:])
	case "order":
		return runOrder(args[1:])
	case "list", "ls":
		return runList(args[1:])
	case "show", "get":
		return runShow(args[1:])
	case "rm", "remove", "delete":
		return runRemove(args[1:])
	case "export":
		return runCopyExport(args[1:])
	case "exports":
		return runCopyExports(args[1:])
	}

	parser := cli.NewParser()
	var filePath string
	var verbose bool
	var showHelp bool
	parser.String(&filePath, "file", "f")
	parser.Bool(&verbose, "verbose", "v")
	parser.Bool(&showHelp, "help", "h")

	pos, err := parser.Parse(args)
	if err != nil {
		return err
	}
	if showHelp {
		printHelp()
		return nil
	}

	if strings.TrimSpace(filePath) != "" {
		if len(pos) > 0 {
			return cli.Exit(2, "unexpected argument '%s' with --file (did you mean 'reta c set %s --file %s'?)", pos[0], pos[0], filePath)
		}
		return copyOneOffFile(filePath)
	}

	if len(pos) == 0 {
		return runInteractive(verbose)
	}
	if len(pos) > 1 {
		return cli.Exit(2, "unexpected argument: %s", pos[1])
	}

	store, err := loadStore()
	if err != nil {
		return cli.Wrap(1, err, "loading prompts")
	}
	return copyNamedPrompt(pos[0], store)
}
