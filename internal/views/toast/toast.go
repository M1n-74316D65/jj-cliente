// Package toast renders stacked, auto-dismissing notifications with optional
// action callbacks (such as Undo/Redo) and severity styling.
package toast

import (
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

const (
	// DefaultAutoHide is the default toast display lifetime before dismissal.
	DefaultAutoHide = 6 * time.Second
	maxVisible      = 3
)

// Severity classifies toast appearance.
type Severity uint8

const (
	SeverityInfo Severity = iota
	SeverityWarn
	SeverityError
)

// Item describes a single active toast notification.
type Item struct {
	ID          uint64
	Message     string
	Severity    Severity
	ActionLabel string
	OnAction    func()
}

// State holds the active stacked toasts and manages auto-dismiss timers.
type State struct {
	Items *ui.Signal[[]Item]

	mu       sync.Mutex
	items    []Item
	autoHide time.Duration
	dispatch func(func())
	nextID   uint64
	timers   map[uint64]*time.Timer
	closed   bool
}

// NewState constructs a toast State with the given auto-hide duration (0 -> 6s,
// negative disables auto-hide timers).
func NewState(autoHide time.Duration, dispatch func(func())) *State {
	if autoHide == 0 {
		autoHide = DefaultAutoHide
	}
	return &State{
		Items:    ui.NewSignalFunc([]Item(nil), nil),
		autoHide: autoHide,
		dispatch: dispatch,
		timers:   make(map[uint64]*time.Timer),
	}
}

// SetDispatch configures the UI-thread dispatcher used by timer callbacks.
func (st *State) SetDispatch(fn func(func())) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.dispatch = fn
	st.mu.Unlock()
}

// Push adds a new toast (keeping at most 3 newest visible) and returns its ID.
// Must be called on the UI thread.
func (st *State) Push(msg string, sev Severity, actionLabel string, onAction func()) uint64 {
	if st == nil {
		return 0
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return 0
	}
	st.nextID++
	id := st.nextID
	autoHide := st.autoHide
	hasDispatch := st.dispatch != nil
	item := Item{
		ID:          id,
		Message:     msg,
		Severity:    sev,
		ActionLabel: actionLabel,
		OnAction:    onAction,
	}

	next := append(append([]Item(nil), st.items...), item)
	var evictedIDs []uint64
	if len(next) > maxVisible {
		drop := len(next) - maxVisible
		for _, old := range next[:drop] {
			evictedIDs = append(evictedIDs, old.ID)
		}
		next = next[drop:]
	}
	st.items = next
	snapshot := append([]Item(nil), next...)

	for _, eid := range evictedIDs {
		if t, ok := st.timers[eid]; ok {
			t.Stop()
			delete(st.timers, eid)
		}
	}
	if autoHide > 0 && hasDispatch {
		st.timers[id] = time.AfterFunc(autoHide, func() {
			st.dismissFromTimer(id)
		})
	}
	st.mu.Unlock()

	st.Items.Set(snapshot)
	return id
}

func (st *State) dismissFromTimer(id uint64) {
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	dispatch := st.dispatch
	st.mu.Unlock()

	if dispatch != nil {
		dispatch(func() { st.Dismiss(id) })
	}
}

// Dismiss removes toast id if present and stops its timer.
// Must be called on the UI thread.
func (st *State) Dismiss(id uint64) {
	if st == nil {
		return
	}
	st.mu.Lock()
	if t, ok := st.timers[id]; ok {
		t.Stop()
		delete(st.timers, id)
	}
	next := make([]Item, 0, len(st.items))
	for _, it := range st.items {
		if it.ID != id {
			next = append(next, it)
		}
	}
	st.items = next
	snapshot := append([]Item(nil), next...)
	st.mu.Unlock()

	st.Items.Set(snapshot)
}

// Close stops all pending auto-dismiss timers.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.closed = true
	for id, t := range st.timers {
		t.Stop()
		delete(st.timers, id)
	}
	st.mu.Unlock()
}

// View mounts the stacked bottom-right toast overlay over the window.
func View(st *State) {
	if st == nil {
		return
	}
	ui.Show(func() bool { return len(st.Items.Get()) > 0 }, func() {
		ui.Overlay(func() {
			ui.Column().Style(
				s.Position(s.Absolute),
				s.Bottom(theme.StatusBarHeight+theme.Space3),
				s.Right(theme.Space4),
				s.Gap(theme.Space2),
				s.MaxWidth(440),
			).Children(func() {
				ui.Dynamic(func() {
					for _, item := range st.Items.Get() {
						it := item
						renderCard(st, it)
					}
				})
			})
		})
	})
}

func renderCard(st *State, it Item) {
	bg, border, fg := theme.InfoBannerBG, theme.InfoBannerBorder, theme.InfoBannerText
	icon := icons.Check
	switch it.Severity {
	case SeverityWarn:
		bg, border, fg = theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText
		icon = icons.AlertTriangle
	case SeverityError:
		bg, border, fg = theme.DangerBannerBG, theme.DangerBannerBorder, theme.DangerBannerText
		icon = icons.AlertTriangle
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(theme.Space2, theme.Space3),
		s.Gap(theme.Space2),
		s.Align(s.Center),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Radius(theme.RadiusLG),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.2)}),
	).Children(func() {
		icons.SM(icon).Style(s.TextColor(fg), s.Shrink(0))
		ui.Text(it.Message).Style(s.TextColor(fg), s.FontSize(theme.TextSM), s.Grow(1), s.Width(s.Fill))

		if it.ActionLabel != "" && it.OnAction != nil {
			act := it.OnAction
			id := it.ID
			ui.Button(it.ActionLabel).
				Label("Toast "+it.ActionLabel).
				Style(s.Height(24), s.Padding(0, theme.Space2), s.FontSize(theme.TextXS), s.FontWeight(s.Semibold), s.Radius(theme.RadiusSM)).
				OnClick(func() {
					st.Dismiss(id)
					act()
				})
		}

		id := it.ID
		ui.ButtonBase().
			Label("Dismiss notification").
			Tooltip(func() string { return i18n.T("common_dismiss") }).
			Style(
				s.Width(22),
				s.Height(22),
				s.Radius(theme.RadiusSM),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.TextColor(fg),
				s.Hover(s.Background(theme.SurfaceHoverBG)),
				theme.FocusRing,
			).
			OnClick(func() {
				st.Dismiss(id)
			}).
			Children(func() {
				icons.XS(icons.Close)
			})
	})
}
