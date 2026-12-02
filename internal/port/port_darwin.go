//go:build darwin

package port

import (
	"fmt"
	"os/exec"
)

func collectPorts() ([]portEntry, error) {
	if _, err := exec.LookPath("lsof"); err != nil {
		return nil, fmt.Errorf("lsof is not available")
	}
	return collectLsofPorts(dockerPortMap())
}

func collectPIDsForPort(port string) []string {
	return collectLsofPIDsForPort(port)
}
