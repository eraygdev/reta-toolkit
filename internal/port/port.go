package port

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/eraygdev/reta-toolkit/internal/cli"
	"github.com/eraygdev/reta-toolkit/internal/ui"
)

const (
	minUserPort       = 1024
	minValidPort      = 1
	maxValidPort      = 65535
	maxImageColLen    = 22
	truncatedImageLen = 19
	dockerFieldsCount = 4
)

type portEntry struct {
	Port    string
	Command string
	PID     string
	Addr    string
}

type killPlan struct {
	dockerNames []string
	pids        []string
	report      []string
	risky       []string
	notFound    []string
}

var knownSystemPorts = map[string]bool{
	"22": true, "53": true, "80": true, "123": true, "443": true, "631": true,
	"3306": true, "5432": true, "6379": true, "27017": true, "11211": true,
}

var wellKnownServices = map[string]string{
	"22": "ssh", "53": "dns", "80": "http", "123": "ntp", "443": "https",
	"631": "cups", "3306": "mysql", "5432": "postgres", "6379": "redis",
	"27017": "mongodb", "11211": "memcached",
}

func printHelp() {
	fmt.Println("reta port — list or kill listening ports")
	fmt.Println("")
	fmt.Println("Usage: reta port <command> [args]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  list              List all listening ports (grouped)")
	fmt.Println("  list <PORT>       Show only the process on PORT")
	fmt.Println("  kill              Interactive selector (pick from a menu)")
	fmt.Println("  kill <PORT>       Kill whatever listens on PORT")
	fmt.Println("  docker            List all active/running Docker containers")
	fmt.Println("")
	fmt.Println("Port classes:")
	fmt.Println("  [SYSTEM]  Privileged (<1024) or known service ports (22, 53, 443, ...)")
	fmt.Println("  [DOCKER]  Handled by a docker container")
	fmt.Println("  [USER]    Regular user processes")
}

var (
	etcServicesOnce sync.Once
	etcServicesMap  map[string]string
)

func loadEtcServices() map[string]string {
	etcServicesOnce.Do(func() {
		etcServicesMap = make(map[string]string)
		if runtime.GOOS == "windows" {
			return
		}
		f, err := os.Open("/etc/services")
		if err != nil {
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			proto := fields[1]
			if strings.HasSuffix(proto, "/tcp") || strings.HasSuffix(proto, "/udp") {
				p := proto[:len(proto)-4]
				if _, exists := etcServicesMap[p]; !exists {
					etcServicesMap[p] = fields[0]
				}
			}
		}
	})
	return etcServicesMap
}

func serviceNameFor(port string) string {
	if s, ok := wellKnownServices[port]; ok {
		return s
	}
	return loadEtcServices()[port]
}

func portClass(port, pid string) string {
	if pid == "docker" {
		return "docker"
	}
	if knownSystemPorts[port] {
		return "system"
	}
	if p, err := strconv.Atoi(port); err == nil && p < minUserPort {
		return "system"
	}
	return "user"
}

func hasDockerBinary() bool {
	_, err := exec.LookPath("docker")
	return err == nil
}

func parseDockerPortMappings(raw string) map[string]string {
	outMap := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		name, portStr, ok := strings.Cut(line, "|")
		if !ok || strings.TrimSpace(portStr) == "" {
			continue
		}
		for _, mapping := range strings.Split(portStr, ",") {
			m := strings.TrimSpace(mapping)
			if strings.HasSuffix(strings.ToLower(m), "/udp") {
				continue
			}
			arrowIdx := strings.Index(m, "->")
			if arrowIdx <= 0 {
				continue
			}
			left := m[:arrowIdx]
			colonIdx := strings.LastIndex(left, ":")
			if colonIdx >= 0 && colonIdx+1 < len(left) {
				p := left[colonIdx+1:]
				if _, err := strconv.Atoi(p); err == nil {
					outMap[p] = name
				}
			}
		}
	}
	return outMap
}

func dockerPortMap() map[string]string {
	if !hasDockerBinary() {
		return make(map[string]string)
	}
	out, err := exec.Command("docker", "ps", "--format", "{{.Names}}|{{.Ports}}").Output()
	if err != nil {
		return make(map[string]string)
	}
	return parseDockerPortMappings(string(out))
}

func formatEntry(e portEntry) string {
	return fmt.Sprintf("%-8s %-20s %-8s %s", e.Port, e.Command, e.PID, e.Addr)
}

func parsePositivePID(raw string) (int, bool) {
	pid, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func validatePort(port string) error {
	p, err := strconv.Atoi(port)
	if err != nil || p < minValidPort || p > maxValidPort {
		return fmt.Errorf("invalid port '%s' (must be %d-%d)", port, minValidPort, maxValidPort)
	}
	return nil
}

func groupPortsByClass(entries []portEntry) (sysEntries, dkrEntries, usrEntries []portEntry) {
	for _, e := range entries {
		switch portClass(e.Port, e.PID) {
		case "system":
			sysEntries = append(sysEntries, e)
		case "docker":
			dkrEntries = append(dkrEntries, e)
		default:
			usrEntries = append(usrEntries, e)
		}
	}
	return sysEntries, dkrEntries, usrEntries
}

func printGroup(label string, entries []portEntry) {
	if len(entries) == 0 {
		return
	}
	c := ui.Colors()
	fmt.Printf("\n  %s%s%s\n", c.Bold, label, c.Reset)
	for _, e := range entries {
		fmt.Printf("  %s\n", formatEntry(e))
	}
}

func cmdDocker() error {
	palette := ui.Colors()
	if !hasDockerBinary() {
		return cli.Exit(1, "Docker is not available or not running.")
	}
	out, err := exec.Command("docker", "ps", "--format", "{{.Names}}|{{.Image}}|{{.Status}}|{{.Ports}}").Output()
	if err != nil {
		return cli.Exit(1, "Docker is not available or not running.")
	}
	if strings.TrimSpace(string(out)) == "" {
		ui.PrintDim(os.Stdout, "No running Docker containers found.")
		return nil
	}

	fmt.Printf("\n  %s%-20s %-22s %-12s %s%s\n", palette.Bold, "NAME", "IMAGE", "STATUS", "PORTS", palette.Reset)
	fmt.Println("  ────────────────────────────────────────────────────────────────────────────────")

	for _, raw := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if raw == "" {
			continue
		}
		parts := strings.SplitN(raw, "|", dockerFieldsCount)
		if len(parts) < dockerFieldsCount {
			continue
		}
		name, image, status, ports := parts[0], parts[1], parts[2], parts[3]

		for _, rep := range [][2]string{
			{"minutes", "m"}, {"minute", "m"},
			{"hours", "h"}, {"hour", "h"},
			{"days", "d"}, {"day", "d"},
			{"seconds", "s"}, {"second", "s"},
			{"About an ", "~ "}, {"Up an ", "Up 1 "},
		} {
			status = strings.ReplaceAll(status, rep[0], rep[1])
		}

		if strings.TrimSpace(ports) == "" {
			ports = "-"
		} else {
			ports = strings.ReplaceAll(ports, "[::]:", "")
			ports = strings.ReplaceAll(ports, "0.0.0.0:", "")
			seen := make(map[string]bool)
			var uniq []string
			for _, p := range strings.Split(ports, ",") {
				trimmed := strings.TrimSpace(p)
				if trimmed != "" && !seen[trimmed] {
					seen[trimmed] = true
					uniq = append(uniq, trimmed)
				}
			}
			ports = strings.Join(uniq, ", ")
		}

		if len(image) > maxImageColLen {
			image = image[:truncatedImageLen] + "..."
		}
		fmt.Printf("  %s%-20s%s %-22s %-12s %s\n", palette.Cyan, name, palette.Reset, image, status, ports)
	}
	fmt.Println("")
	return nil
}

func cmdList(args []string) error {
	filter := ""
	if len(args) > 0 {
		filter = args[0]
		if err := validatePort(filter); err != nil {
			return cli.Exit(1, "%s", err.Error())
		}
	}
	entries, err := collectPorts()
	if err != nil {
		return cli.Wrap(1, err, "listing listening ports")
	}
	if len(entries) == 0 {
		ui.PrintDim(os.Stdout, "No listening ports found.")
		return nil
	}

	var filtered []portEntry
	for _, e := range entries {
		if filter == "" || e.Port == filter {
			filtered = append(filtered, e)
		}
	}
	if len(filtered) == 0 {
		ui.PrintDim(os.Stdout, fmt.Sprintf("No process listening on port %s.", filter))
		return nil
	}

	sysEntries, dkrEntries, usrEntries := groupPortsByClass(filtered)
	palette := ui.Colors()
	fmt.Printf("  %s%-8s %-20s %-8s %s%s\n", palette.Bold, "PORT", "COMMAND", "PID", "ADDRESS", palette.Reset)
	printGroup("SYSTEM", sysEntries)
	printGroup("DOCKER", dkrEntries)
	printGroup("USER", usrEntries)
	return nil
}

func cmdKillByPort(port string) error {
	if err := validatePort(port); err != nil {
		return cli.Exit(1, "%s", err.Error())
	}
	dkrMap := dockerPortMap()
	if container, ok := dkrMap[port]; ok {
		fmt.Println("")
		fmt.Printf("Port %s is handled by Docker container: %s\n", port, container)
		if !ui.ConfirmYes(os.Stdout, "Stop this container? [y/N] ") {
			ui.PrintDim(os.Stdout, "Cancelled.")
			return nil
		}
		if err := exec.Command("docker", "stop", container).Run(); err != nil {
			return cli.Wrap(1, err, "stopping container %s", container)
		}
		ui.StatusOK(os.Stdout, fmt.Sprintf("stopped container %s (port %s released)", container, port))
		return nil
	}

	pids := collectPIDsForPort(port)
	if len(pids) == 0 {
		ui.PrintDim(os.Stdout, fmt.Sprintf("No process listening on port %s (or you need elevated privileges).", port))
		return nil
	}

	if portClass(port, "-") == "system" {
		fmt.Println("")
		ui.StatusWarn(os.Stdout, fmt.Sprintf("Port %s is a system service port.", port))
		fmt.Println("         Stopping it can break networking, printing, or other")
		fmt.Println("         system services.")
		fmt.Println("")
		if !ui.ConfirmYes(os.Stdout, "Really continue? [y/N] ") {
			ui.PrintDim(os.Stdout, "Cancelled.")
			return nil
		}
	}

	fmt.Println("")
	fmt.Printf("Target: port %s\n", port)
	fmt.Printf("PIDs:   %s\n", strings.Join(pids, " "))
	fmt.Println("")
	if !ui.ConfirmYes(os.Stdout, "Kill these processes? [y/N] ") {
		ui.PrintDim(os.Stdout, "Cancelled.")
		return nil
	}

	killed := killPIDs(pids)
	if killed == 0 && len(pids) > 0 {
		ui.StatusFail(os.Stdout, fmt.Sprintf("Could not terminate process(es) on port %s (Permission Denied)", port))
		if runtime.GOOS == "windows" {
			fmt.Println("         Fix: Re-run PowerShell or Terminal as Administrator.")
		} else {
			fmt.Printf("         Fix: Retry with sudo: sudo reta port kill %s\n", port)
		}
		return cli.Exit(1, "")
	}
	ui.StatusOK(os.Stdout, fmt.Sprintf("Killed %d process(es).", killed))
	return nil
}

func executeKillPlan(plan killPlan) error {
	hasFailure := false
	fmt.Println("")
	if len(plan.dockerNames) > 0 {
		cmdArgs := append([]string{"stop"}, plan.dockerNames...)
		if err := exec.Command("docker", cmdArgs...).Run(); err == nil {
			ui.StatusOK(os.Stdout, fmt.Sprintf("stopped container(s): %s", strings.Join(plan.dockerNames, " ")))
		} else {
			ui.StatusErr(os.Stderr, fmt.Sprintf("failed to stop container(s): %s", strings.Join(plan.dockerNames, " ")))
			hasFailure = true
		}
	}
	if len(plan.pids) > 0 {
		killed := killPIDs(plan.pids)
		if killed == 0 {
			ui.StatusFail(os.Stdout, "Could not terminate process(es) (Permission Denied)")
			if runtime.GOOS == "windows" {
				fmt.Println("         Fix: Re-run PowerShell or Terminal as Administrator.")
			} else {
				fmt.Println("         Fix: Retry with sudo: sudo reta port kill ...")
			}
			hasFailure = true
		} else {
			ui.StatusOK(os.Stdout, fmt.Sprintf("killed %d process(es)", killed))
		}
	}
	if hasFailure {
		return cli.Exit(1, "")
	}
	return nil
}

func cmdKillInteractive() error {
	entries, err := collectPorts()
	if err != nil {
		return cli.Wrap(1, err, "listing listening ports")
	}
	if len(entries) == 0 {
		ui.PrintDim(os.Stdout, "No listening ports found.")
		return nil
	}

	sysList, dkrList, usrList := groupPortsByClass(entries)
	ordered := append(append(sysList, dkrList...), usrList...)

	fmt.Println("Listening ports:")
	fmt.Println("")
	for i, e := range ordered {
		tag := "[USER]  "
		switch portClass(e.Port, e.PID) {
		case "system":
			tag = "[SYSTEM]"
		case "docker":
			tag = "[DOCKER]"
		}
		fmt.Printf("  %2d) %s %s\n", i+1, tag, formatEntry(e))
	}
	fmt.Println("")

	fmt.Print("Select (index/port, space or comma separated, q to quit): ")
	choice, readErr := ui.ReadLine()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return cli.Wrap(1, readErr, "reading selection")
	}
	choice = strings.TrimSpace(choice)
	if choice == "" || strings.EqualFold(choice, "q") {
		return nil
	}

	plan := buildKillPlan(choice, ordered)
	for _, missingTok := range plan.notFound {
		ui.StatusWarn(os.Stdout, fmt.Sprintf("Not found: %s", missingTok))
	}
	if len(plan.dockerNames) == 0 && len(plan.pids) == 0 {
		ui.PrintDim(os.Stdout, "Nothing to kill.")
		return nil
	}

	fmt.Println("")
	fmt.Println("Targets:")
	for _, item := range plan.report {
		fmt.Printf("  - %s\n", item)
	}

	if len(plan.risky) > 0 {
		fmt.Println("")
		ui.StatusWarn(os.Stdout, fmt.Sprintf("You are about to stop system service port(s): %s", strings.Join(plan.risky, " ")))
		fmt.Println("         This can break networking, printing, databases, or other")
		fmt.Println("         system services. Proceed with extreme caution.")
		fmt.Println("")
		if !ui.ConfirmYes(os.Stdout, "Really continue? [y/N] ") {
			ui.PrintDim(os.Stdout, "Cancelled.")
			return nil
		}
	} else {
		fmt.Println("")
		if !ui.ConfirmYes(os.Stdout, "Proceed? [y/N] ") {
			ui.PrintDim(os.Stdout, "Cancelled.")
			return nil
		}
	}
	return executeKillPlan(plan)
}

func buildKillPlan(choice string, ordered []portEntry) killPlan {
	var plan killPlan
	seenEntries := make(map[string]bool)
	seenDocker := make(map[string]bool)
	seenPIDs := make(map[string]bool)
	seenRisky := make(map[string]bool)

	for _, tok := range strings.Fields(strings.ReplaceAll(choice, ",", " ")) {
		var matches []portEntry
		if idx, err := strconv.Atoi(tok); err == nil && idx >= 1 && idx <= len(ordered) {
			matches = append(matches, ordered[idx-1])
		}
		if len(matches) == 0 {
			for i := range ordered {
				if ordered[i].Port == tok {
					matches = append(matches, ordered[i])
				}
			}
		}
		if len(matches) == 0 {
			plan.notFound = append(plan.notFound, tok)
			continue
		}

		for _, selected := range matches {
			entryKey := selected.Port + "\x00" + selected.PID
			if seenEntries[entryKey] {
				continue
			}
			seenEntries[entryKey] = true

			switch selected.PID {
			case "docker":
				if !seenDocker[selected.Command] {
					seenDocker[selected.Command] = true
					plan.dockerNames = append(plan.dockerNames, selected.Command)
				}
				plan.report = append(plan.report, fmt.Sprintf("port %s -> docker container %s", selected.Port, selected.Command))
			case "", "-":
				plan.report = append(plan.report, fmt.Sprintf("port %s -> no PID visible (elevated privileges may be needed)", selected.Port))
			default:
				if !seenPIDs[selected.PID] {
					seenPIDs[selected.PID] = true
					plan.pids = append(plan.pids, selected.PID)
				}
				plan.report = append(plan.report, fmt.Sprintf("port %s -> PID %s (%s)", selected.Port, selected.PID, selected.Command))
			}
			if portClass(selected.Port, selected.PID) == "system" && !seenRisky[selected.Port] {
				seenRisky[selected.Port] = true
				plan.risky = append(plan.risky, selected.Port)
			}
		}
	}
	return plan
}

// Run manages listening ports.
func Run(args []string) error {
	if len(args) == 0 {
		printHelp()
		return nil
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "list", "ls":
		return cmdList(rest)
	case "kill":
		if len(rest) > 0 {
			return cmdKillByPort(rest[0])
		}
		return cmdKillInteractive()
	case "docker", "ps":
		return cmdDocker()
	case "help", "--help", "-h", "":
		printHelp()
		return nil
	default:
		ui.PrintCommandError(os.Stderr, fmt.Sprintf("unknown subcommand '%s'", sub), "Run: reta port help")
		return cli.Exit(1, "")
	}
}
