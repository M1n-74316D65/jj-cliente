// Package icons bundles jj-cliente's uniform 24×24 outline SVG icon set
// (Lucide-compatible geometry, 1.75px stroke, currentColor) parsed once at
// startup for rendering via MyGo's ui.Icon.
package icons

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	svgHead = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">`
	svgTail = `</svg>`
)

// Entry pairs an icon's canonical name with its parsed *ui.SVG for catalog
// inspection and automated rendering tests.
type Entry struct {
	Name string
	SVG  *ui.SVG
}

func mustIcon(inner string) *ui.SVG {
	return ui.MustParseSVG([]byte(svgHead + inner + svgTail))
}

// Parsed icon assets (allocated once at init, never inside ui.View).
var (
	// Remote & history actions.
	Fetch    = mustIcon(`<path d="M12 15V3"/><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/>`)
	Push     = mustIcon(`<path d="M12 3v12"/><path d="m17 8-5-5-5 5"/><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>`)
	Undo     = mustIcon(`<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11"/>`)
	Redo     = mustIcon(`<path d="m15 14 5-5-5-5"/><path d="M20 9H9.5A5.5 5.5 0 0 0 4 14.5A5.5 5.5 0 0 0 9.5 20H13"/>`)
	Refresh  = mustIcon(`<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>`)
	History  = mustIcon(`<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/>`)
	Terminal = mustIcon(`<path d="m4 17 6-6-6-6"/><path d="M12 19h8"/>`)

	// Navigation & workbench chrome.
	Search     = mustIcon(`<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`)
	Command    = mustIcon(`<path d="M15 6v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3V6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3"/>`)
	Settings   = mustIcon(`<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`)
	FolderOpen = mustIcon(`<path d="m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/>`)
	FolderGit  = mustIcon(`<path d="M9 20H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H20a2 2 0 0 1 2 2v5"/><circle cx="13" cy="12" r="2"/><path d="M18 19c-2.8 0-5-2.2-5-5v8"/><circle cx="20" cy="19" r="2"/>`)
	FolderPlus = mustIcon(`<path d="M12 10v6"/><path d="M9 13h6"/><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
	Download   = mustIcon(`<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/>`)
	PanelLeft  = mustIcon(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/>`)
	Filter     = mustIcon(`<polygon points="22 3 2 3 10 12.46 10 19 14 21 14 12.46 22 3"/>`)

	// VCS semantics.
	GitBranch     = mustIcon(`<line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/>`)
	GitCommit     = mustIcon(`<circle cx="12" cy="12" r="3"/><line x1="3" x2="9" y1="12" y2="12"/><line x1="15" x2="21" y1="12" y2="12"/>`)
	GitMerge      = mustIcon(`<circle cx="18" cy="18" r="3"/><circle cx="6" cy="6" r="3"/><path d="M6 21V9a9 9 0 0 0 9 9"/>`)
	Tag           = mustIcon(`<path d="M12.586 2.586A2 2 0 0 0 11.172 2H4a2 2 0 0 0-2 2v7.172a2 2 0 0 0 .586 1.414l8.704 8.704a2.426 2.426 0 0 0 3.42 0l6.58-6.58a2.426 2.426 0 0 0 0-3.42z"/><circle cx="7.5" cy="7.5" r=".5" fill="currentColor"/>`)
	Lock          = mustIcon(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`)
	AlertTriangle = mustIcon(`<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>`)
	Split         = mustIcon(`<path d="M16 3h5v5"/><path d="M8 3H3v5"/><path d="M12 22v-8.3a4 4 0 0 0-1.172-2.872L3 3"/><path d="m15 9 6-6"/>`)
	FileDiff      = mustIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M9 10h6"/><path d="M12 13V7"/><path d="M9 17h6"/>`)
	FileCode      = mustIcon(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="m10 13-2 2 2 2"/><path d="m14 17 2-2-2-2"/>`)

	// Micro-actions, chevrons, and settings categories.
	Copy         = mustIcon(`<rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	Check        = mustIcon(`<path d="M20 6 9 17l-5-5"/>`)
	Plus         = mustIcon(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
	Close        = mustIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	ChevronDown  = mustIcon(`<path d="m6 9 6 6 6-6"/>`)
	ChevronRight = mustIcon(`<path d="m9 18 6-6-6-6"/>`)
	Sliders      = mustIcon(`<line x1="21" x2="14" y1="4" y2="4"/><line x1="10" x2="3" y1="4" y2="4"/><line x1="21" x2="12" y1="12" y2="12"/><line x1="8" x2="3" y1="12" y2="12"/><line x1="21" x2="16" y1="20" y2="20"/><line x1="12" x2="3" y1="20" y2="20"/><line x1="14" x2="14" y1="2" y2="6"/><line x1="8" x2="8" y1="10" y2="14"/><line x1="16" x2="16" y1="18" y2="22"/>`)
	Keyboard     = mustIcon(`<path d="M10 8h.01"/><path d="M12 12h.01"/><path d="M14 8h.01"/><path d="M16 12h.01"/><path d="M18 8h.01"/><path d="M6 8h.01"/><path d="M7 16h10"/><path d="M8 12h.01"/><rect width="20" height="16" x="2" y="4" rx="2"/>`)
	GripVertical = mustIcon(`<circle cx="9" cy="12" r="1"/><circle cx="9" cy="5" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="15" cy="19" r="1"/>`)
	HelpCircle   = mustIcon(`<circle cx="12" cy="12" r="10"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><line x1="12" x2="12.01" y1="17" y2="17"/>`)
	BookOpen     = mustIcon(`<path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"/><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"/>`)
)

// All returns every registered icon in deterministic order.
func All() []Entry {
	return []Entry{
		{"Fetch", Fetch},
		{"Push", Push},
		{"Undo", Undo},
		{"Redo", Redo},
		{"Refresh", Refresh},
		{"History", History},
		{"Terminal", Terminal},
		{"Search", Search},
		{"Command", Command},
		{"Settings", Settings},
		{"FolderOpen", FolderOpen},
		{"FolderGit", FolderGit},
		{"FolderPlus", FolderPlus},
		{"Download", Download},
		{"PanelLeft", PanelLeft},
		{"Filter", Filter},
		{"GitBranch", GitBranch},
		{"GitCommit", GitCommit},
		{"GitMerge", GitMerge},
		{"Tag", Tag},
		{"Lock", Lock},
		{"AlertTriangle", AlertTriangle},
		{"Split", Split},
		{"FileDiff", FileDiff},
		{"FileCode", FileCode},
		{"Copy", Copy},
		{"Check", Check},
		{"Plus", Plus},
		{"Close", Close},
		{"ChevronDown", ChevronDown},
		{"ChevronRight", ChevronRight},
		{"Sliders", Sliders},
		{"Keyboard", Keyboard},
		{"GripVertical", GripVertical},
		{"HelpCircle", HelpCircle},
		{"BookOpen", BookOpen},
	}
}

// Render returns a ui.Icon sized to size×size DIPs inheriting current text color.
func Render(svg *ui.SVG, size float32) ui.Element {
	return ui.Icon(svg).Style(s.Width(size), s.Height(size), s.Shrink(0))
}

// XS renders a 12×12 icon for inline badges and micro-affordances.
func XS(svg *ui.SVG) ui.Element { return Render(svg, 12) }

// SM renders a 14×14 icon for toolbars, tabs, and compact list rows.
func SM(svg *ui.SVG) ui.Element { return Render(svg, 14) }

// MD renders a 16×16 icon for sidebar navigation and primary action rows.
func MD(svg *ui.SVG) ui.Element { return Render(svg, 16) }

// LG renders a 20×20 icon for empty states and dialogs.
func LG(svg *ui.SVG) ui.Element { return Render(svg, 20) }
