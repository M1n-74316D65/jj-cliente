package logview

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
)

// DragPayload carries one or more mutable commit IDs dragged from a log row handle.
type DragPayload struct {
	CommitIDs []string
	Label     string
}

// DropZone identifies which vertical third of a target commit row was hovered/dropped.
type DropZone uint8

const (
	ZoneNone DropZone = iota
	ZoneBefore
	ZoneOnto
	ZoneAfter
)

// DropAction identifies the mutation mapped from held keyboard modifiers during drop.
type DropAction uint8

const (
	DropRebaseRevision DropAction = iota
	DropRebaseSource
	DropSquash
)

// ComputeDropZone classifies localY within [0, height] into top (-B), middle (-o), or bottom (-A).
func ComputeDropZone(localY, height float32) DropZone {
	if height <= 0 {
		return ZoneOnto
	}
	third := height / 3
	if localY < third {
		return ZoneBefore
	}
	if localY <= third*2 {
		return ZoneOnto
	}
	return ZoneAfter
}

// DropActionFromMods maps held modifier keys to a rebase/squash drop action.
func DropActionFromMods(mods ui.Modifiers) DropAction {
	if mods&ui.Alt != 0 {
		return DropSquash
	}
	if mods&ui.Shift != 0 {
		return DropRebaseSource
	}
	return DropRebaseRevision
}

// FormatDropCommand builds the human-readable CLI command preview shown in the DnD overlay.
func FormatDropCommand(payload DragPayload, targetCommitID, targetShort string, zone DropZone, action DropAction) string {
	if len(payload.CommitIDs) == 0 || targetCommitID == "" || zone == ZoneNone {
		return ""
	}
	if slices.Contains(payload.CommitIDs, targetCommitID) {
		return ""
	}
	src := payload.Label
	if src == "" {
		if len(payload.CommitIDs) == 1 {
			src = shortCommit(payload.CommitIDs[0])
		} else {
			src = fmt.Sprintf("%d revisions", len(payload.CommitIDs))
		}
	}
	tgt := targetShort
	if tgt == "" {
		tgt = shortCommit(targetCommitID)
	}

	if action == DropSquash {
		return fmt.Sprintf("jj squash -f %s -t %s -u", src, tgt)
	}

	modeFlag := "-r"
	if action == DropRebaseSource {
		modeFlag = "-s"
	}
	destFlag := "-o"
	switch zone {
	case ZoneBefore:
		destFlag = "-B"
	case ZoneAfter:
		destFlag = "-A"
	}
	return fmt.Sprintf("jj rebase %s %s %s %s", modeFlag, src, destFlag, tgt)
}

func shortCommit(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
