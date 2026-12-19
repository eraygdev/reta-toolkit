package modules

import (
	"github.com/eraygdev/reta-toolkit/internal/apply"
	"github.com/eraygdev/reta-toolkit/internal/clean"
	"github.com/eraygdev/reta-toolkit/internal/exporter"
	"github.com/eraygdev/reta-toolkit/internal/port"
	"github.com/eraygdev/reta-toolkit/internal/subsystem"
)

// All returns registered subsystem descriptors.
func All() []subsystem.Descriptor {
	return []subsystem.Descriptor{
		clean.Subsystem(),
		port.Subsystem(),
		apply.Subsystem(),
		exporter.Subsystem(),
	}
}

// Visible returns help-visible subsystem descriptors.
func Visible() []subsystem.Descriptor {
	all := All()
	visible := make([]subsystem.Descriptor, 0, len(all))
	for _, desc := range all {
		if !desc.Hidden {
			visible = append(visible, desc)
		}
	}
	return visible
}

// Match resolves subsystem by command name.
func Match(cmdName string) (subsystem.Descriptor, bool) {
	for _, desc := range All() {
		if desc.Matches(cmdName) {
			return desc, true
		}
	}
	return subsystem.Descriptor{}, false
}

// ApplyHUDSetting propagates HUD state change.
func ApplyHUDSetting(val string) {
	for _, desc := range All() {
		if desc.SetHUD != nil {
			desc.SetHUD(val)
		}
	}
}
