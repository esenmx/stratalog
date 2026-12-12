// Package ui implements strata's Bubble Tea v2 TUI: one collapsed line per
// record with vital-key previews, opening into a foldable JSON & multi-line
// scalar tree, with layer/level/substring filters, soft-wrap, OSC 52 copy, and
// live follow.
package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samber/lo"

	"github.com/esenmx/stratalog/tools/strata/record"
	"github.com/esenmx/stratalog/tools/strata/termsafe"
	"github.com/esenmx/stratalog/tools/strata/tree"
	"github.com/esenmx/stratalog/tools/strata/vmservice"
)

// MaxEntries caps retained records; the oldest are dropped and counted.
const MaxEntries = 10_000

const restartedLabel = "session restarted"

// Theme-independent styles; colored ones live in [theme].
var (
	dimStyle    = lipgloss.NewStyle().Faint(true)
	matchStyle  = lipgloss.NewStyle().Bold(true).Underline(true)
	statusStyle = lipgloss.NewStyle().Reverse(true)
)

// Options configures a [Model]'s initial filters and target mode.
type Options struct {
	Target string
	Level  int             // index into [record.Levels]
	Layers map[string]bool // lowercased layer names; nil/empty = all
	Query  string          // initial substring filter
	Replay bool            // static capture file or stdin (not live-streaming)
}

// Entry is one record row, or a divider when Divider is set.
type Entry struct {
	Rec     record.Record
	Tree    *tree.Node // Rec.Data, parsed on first touch
	Open    bool
	Divider string

	parseErr      bool
	expandPending bool
	previewDone   bool
	previewText   string
	stack         *tree.Node
	haystack      string // lowercased filter text, built on first match
}

// ConnState is the connection loop's state.
type ConnState int

// Connection states.
const (
	Waiting ConnState = iota
	Connected
	Disconnected
	Replaying
)

type recordMsg struct {
	item      vmservice.Item
	malformed int64
}

type connMsg struct {
	state     ConnState
	detail    string
	malformed int64
}

// RecordMsg delivers one record; malformed is the running count of skipped
// events across connections.
func RecordMsg(it vmservice.Item, malformed int64) tea.Msg {
	return recordMsg{item: it, malformed: malformed}
}

// ConnMsg reports a connection state change; detail is the waited-for path,
// the connected URL, or the disconnect reason.
func ConnMsg(state ConnState, detail string, malformed int64) tea.Msg {
	return connMsg{state: state, detail: detail, malformed: malformed}
}

type rowKind int

const (
	rowHeader rowKind = iota
	rowDivider
	rowCaller
	rowText
	rowErrorText
	rowStackLine
	rowErrorLabel
	rowStackLabel // node: the stack, foldable
	rowNode       // node: a Data tree node
	rowScalarLine // unfolded line of a multi-line string node
)

type row struct {
	kind   rowKind
	entry  *Entry
	node   *tree.Node
	text   string
	depth  int
	index  int // array element index, -1 otherwise
	parent int // rows back to the parent row; 0 = none
}

// rowID identifies a logical row independently of its rendered parent offset
// or slice index.
type rowID struct {
	entry *Entry
	node  *tree.Node
	kind  rowKind
	nth   int // ordinal among the entry's rows sharing node and kind
}

// anchor pins the cursor to a row across rebuilds.
type anchor struct {
	rowID
	seq int // the row's entry position in entryIdx
}

type wrapMemo struct {
	in    string
	width int
	wrap  bool
	out   []string
}

func (r row) matchesSlot(id rowID) bool {
	return r.entry == id.entry && r.node == id.node && r.kind == id.kind
}

type layerBadge struct {
	name  string
	color string
}

// nav is the cursor and viewport position; a copy restores it.
type nav struct {
	cursor, offset int
	// lineOff is the first wrapped line shown of a cursor row taller than the
	// body; it belongs to lineID and is 0 for any row that fits.
	lineOff   int
	lineID    rowID
	fromBelow bool // the cursor stepped up onto its row this update
	// stayIn is the record whose body rows the cursor may rest on this update:
	// the one it was inside when the update began, or entered with Tab.
	stayIn *Entry
}

// Model is the TUI state.
type Model struct {
	target string
	replay bool
	th     theme // Mocha until the terminal reports a light background

	entries  []*Entry
	entryIdx map[*Entry]int // chronological position for cursor anchoring
	nextSeq  int

	rows  []row // visible rows; rebuilt when dirty, appended per record
	dirty bool
	// lost is the cursor's anchor while a rebuild leaves no rows to hold it.
	lost *anchor
	// pendingDivider is owed to rows ahead of the next visible record.
	pendingDivider *Entry

	nav
	cursorWrap wrapMemo
	follow     bool
	wrap       bool
	showHelp   bool
	openAll    bool // E: every record, including later arrivals, fully open
	// selAnchor is the record v started a range selection on, or nil: the
	// selection is every visible record from it through the cursor's.
	selAnchor *Entry

	filter    textinput.Model
	filtering bool
	query     string // lowercased applied filter
	level     int    // index into record.Levels

	layering    bool
	layerCursor int
	layers      map[string]bool       // lowercased active layer filter
	knownLayers map[string]layerBadge // lowercased -> display name & palette

	state       ConnState
	stateDetail string
	notice      string // transient status flash (e.g. "copied")
	records     int    // entries that are not dividers
	dropped     int
	malformed   int64
	warning     string

	width, height int
}

// NewWithOptions returns a model pre-seeded with opts.
func NewWithOptions(opts Options) *Model {
	in := textinput.New()
	in.Prompt = "/"
	in.Placeholder = "filter layer, message, data, error, stack, file"
	q := strings.ToLower(strings.TrimSpace(opts.Query))
	if q != "" {
		in.SetValue(opts.Query)
	}
	layers := map[string]bool{}
	for k, v := range opts.Layers {
		if v {
			layers[strings.ToLower(k)] = true
		}
	}
	lvl := clamp(opts.Level, 0, len(record.Levels)-1)
	st := Waiting
	if opts.Replay {
		st = Replaying
	}
	return &Model{
		target:      opts.Target,
		replay:      opts.Replay,
		th:          neutralTheme,
		entryIdx:    map[*Entry]int{},
		follow:      !opts.Replay,
		filter:      in,
		query:       q,
		level:       lvl,
		layers:      layers,
		knownLayers: map[string]layerBadge{},
		state:       st,
		stateDetail: opts.Target,
	}
}

// Init implements tea.Model; it asks the terminal for its background so
// [theme] can match it.
func (m *Model) Init() tea.Cmd { return tea.RequestBackgroundColor }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.stayIn = m.insideEntry()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.filter.SetWidth(max(msg.Width-2, 1))
	case recordMsg:
		m.malformed = msg.malformed
		m.addRecord(msg.item)
	case tea.BackgroundColorMsg:
		m.th = newTheme(msg.IsDark())
	case connMsg:
		m.malformed = msg.malformed
		m.state, m.stateDetail = msg.state, msg.detail
	case tea.KeyPressMsg:
		m.notice = ""
		switch {
		case msg.String() == "ctrl+c":
			cmd = tea.Quit
		case m.filtering:
			cmd = m.filterKey(msg)
		case m.layering:
			m.layerKey(msg)
		default:
			cmd = m.key(msg)
		}
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse().Button)
	default:
		if m.filtering {
			cmd = m.updateFilter(msg)
		}
	}
	m.settle()
	return m, cmd
}

func (m *Model) filterKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return nil
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.Reset()
		m.setQuery("")
		return nil
	}
	return m.updateFilter(msg)
}

// updateFilter feeds msg to the filter input and applies its value as the
// query on change; pastes arrive as tea.PasteMsg, not key presses.
func (m *Model) updateFilter(msg tea.Msg) tea.Cmd {
	before := m.filter.Value()
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if v := m.filter.Value(); v != before {
		if v != "" {
			m.follow = false
		}
		m.setQuery(v)
	}
	return cmd
}

func (m *Model) layerKey(msg tea.KeyPressMsg) {
	list := m.sortedLayers()
	s := msg.String()
	switch s {
	case "enter", "esc", "f":
		m.layering = false
	case "left", "h":
		if len(list) > 0 {
			m.layerCursor = (m.layerCursor - 1 + len(list)) % len(list)
		}
	case "right", "l":
		if len(list) > 0 {
			m.layerCursor = (m.layerCursor + 1) % len(list)
		}
	case "space":
		if m.layerCursor >= 0 && m.layerCursor < len(list) {
			m.toggleLayer(strings.ToLower(list[m.layerCursor].name))
		}
	case "a":
		clear(m.layers)
		m.refilter()
	default:
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			idx := int(s[0] - '1')
			if idx < len(list) {
				m.layerCursor = idx
				m.toggleLayer(strings.ToLower(list[idx].name))
			}
		}
	}
}

func (m *Model) toggleLayer(lower string) {
	if m.layers[lower] {
		delete(m.layers, lower)
	} else {
		m.layers[lower] = true
	}
	m.refilter()
}

// refilter marks rows stale after a filter change and ends any selection: a
// filter hiding the cursor's record relocates the cursor, which would move
// the selection's far end without a key press.
func (m *Model) refilter() {
	m.dirty, m.selAnchor = true, nil
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "q":
		return tea.Quit
	case "up", "k":
		m.step(-1)
	case "down", "j":
		m.step(1)
	case "pgup":
		m.page(-max(m.bodyHeight()-1, 1))
	case "pgdown":
		m.page(max(m.bodyHeight()-1, 1))
	case "G", "end":
		m.toEnd()
	case "g", "home":
		m.cursor, m.offset, m.lineOff = 0, 0, 0
		m.follow = false
	case "enter", "space":
		if !m.onHeader() {
			m.toggle()
		} else if m.expandAll() {
			m.reveal()
		}
	case "right", "l":
		switch {
		case !m.onHeader():
			if !m.open() {
				m.descend()
			}
		case m.deepen():
			m.reveal()
		default:
			m.descend()
		}
	case "left", "h":
		if m.onHeader() {
			m.shallow()
		} else {
			m.closeOrParent()
		}
	case "tab":
		m.jumpExpandable(1)
	case "shift+tab":
		m.jumpExpandable(-1)
	case "E":
		m.toggleAll()
	case "w":
		m.wrap = !m.wrap
	case "v":
		m.toggleSelect()
	case "y":
		if m.selAnchor != nil {
			return m.yankSelection(describeEntry, "\n\n")
		}
		return m.yankFocused()
	case "Y":
		if m.selAnchor != nil {
			return m.yankSelection(func(e *Entry) string { return string(e.Rec.JSON()) }, "\n")
		}
		return m.yankRecordJSON()
	case "/":
		m.filtering = true
		return m.filter.Focus()
	case "n":
		m.jumpMatch(1)
	case "N":
		m.jumpMatch(-1)
	case "f":
		m.layering = true
		m.layerCursor = clamp(m.layerCursor, 0, max(len(m.knownLayers)-1, 0))
	case "F":
		if len(m.layers) > 0 {
			if len(m.rows) > 0 {
				m.follow = false
			}
			clear(m.layers)
			m.refilter()
		}
	case "esc":
		if m.showHelp {
			m.showHelp = false
			return nil
		}
		if m.selAnchor != nil {
			m.selAnchor = nil
			return nil
		}
		if m.exitRecord() {
			return nil
		}
		if m.query != "" && len(m.rows) > 0 {
			m.follow = false
		}
		m.filter.Reset()
		m.setQuery("")
	case "L":
		m.level = (m.level + 1) % len(record.Levels)
		m.refilter()
	case "?":
		m.showHelp = !m.showHelp
	case "c":
		m.entries, m.rows, m.lost, m.pendingDivider = nil, nil, nil, nil
		m.selAnchor = nil
		m.cursorWrap = wrapMemo{}
		clear(m.entryIdx)
		m.cursor, m.offset, m.records, m.dropped = 0, 0, 0, 0
		m.follow = !m.replay
	}
	return nil
}

// step moves by one line: between records from a header, row by row inside
// one.
func (m *Model) step(dir int) {
	if m.onHeader() {
		m.stepRecord(dir)
	} else {
		m.stepCursor(dir)
	}
}

// page moves by delta lines: the viewport from a header, the cursor inside a
// record.
func (m *Model) page(delta int) {
	if m.onHeader() {
		m.pageRecords(delta)
	} else {
		// Paging out of the record must stop on its header: a cursor left in
		// the previous record's body would snap to that header and skip it.
		h := m.headerOf(m.cursor)
		m.stepCursor(delta)
		if m.cursor < h {
			m.cursor, m.lineOff = h, 0
			m.offset = min(m.offset, h)
		}
	}
}

// stepCursor moves the cursor or its within-row line offset by delta wrapped
// lines (negative = up, positive = down), never skipping lines of a tall row
// or pushing an unread row off screen.
func (m *Model) stepCursor(delta int) {
	if delta == 0 {
		return
	}
	if delta < 0 {
		m.follow = false
		if m.lineOff > 0 {
			m.lineOff = max(m.lineOff+delta, 0)
			return
		}
	} else if hi := m.maxLineOff(); m.lineOff < hi {
		m.lineOff = min(m.lineOff+delta, hi)
		return
	}
	if !m.wrap {
		m.cursor += delta
	} else {
		dir, budget := 1, delta
		if delta < 0 {
			dir, budget = -1, -delta
		}
		for spent := 0; spent < budget; {
			next := m.cursor + dir
			if next < 0 || next >= len(m.rows) {
				break
			}
			prev := m.cursor
			m.cursor = next
			w := len(m.wrappedLines(next))
			if spent > 0 && spent+w > budget {
				m.cursor = prev
				break
			}
			m.fromBelow = dir < 0
			spent += w
		}
	}
	if delta < 0 && m.cursor < m.offset && (m.cursor <= 0 || m.onHeader()) {
		m.offset = max(m.cursor, 0)
	}
}

// jumpRecord moves the cursor to the next record header in dir, reporting
// whether one exists.
func (m *Model) jumpRecord(dir int) bool {
	for i := m.cursor + dir; i >= 0 && i < len(m.rows); i += dir {
		if m.rows[i].kind == rowHeader {
			m.cursor, m.follow = i, false
			return true
		}
	}
	return false
}

func (m *Model) jumpMatch(dir int) {
	if m.query == "" || len(m.rows) == 0 {
		return
	}
	m.follow = false
	n := len(m.rows)
	for step := 1; step <= n; step++ {
		i := (m.cursor + dir*step + n) % n
		r := m.rows[i]
		if r.entry.Divider == "" && strings.Contains(r.entry.search(), m.query) && r.kind == rowHeader {
			m.cursor = i
			m.reveal()
			return
		}
	}
}

func (m *Model) yankFocused() tea.Cmd {
	r, ok := m.current()
	if !ok || r.entry.Divider != "" {
		return nil
	}
	var text string
	switch r.kind {
	case rowNode, rowScalarLine:
		if r.node != nil {
			text = r.node.CopyText()
		}
	case rowErrorLabel, rowErrorText:
		text = r.entry.Rec.Error
	case rowStackLabel, rowStackLine:
		text = r.entry.Rec.Stack
	case rowCaller:
		text = r.entry.Rec.Caller()
	default:
		text = describeEntry(r.entry)
	}
	if text == "" {
		return nil
	}
	m.notice = "copied"
	return tea.SetClipboard(text)
}

// toEnd follows the newest record, or during a selection moves to the last
// one without following, so arrivals never extend the selection.
func (m *Model) toEnd() {
	if m.selAnchor == nil {
		m.follow = true
		return
	}
	m.flush()
	m.land(m.lastHeader())
}

// toggleSelect starts a range selection on the cursor's record, or ends the
// one in progress. Starting stops follow, so arrivals never extend it.
func (m *Model) toggleSelect() {
	if m.selAnchor != nil {
		m.selAnchor = nil
		return
	}
	if r, ok := m.current(); ok && r.entry.Divider == "" {
		m.selAnchor, m.follow = r.entry, false
	}
}

// selBounds is the entryIdx span of the active selection: from the anchor
// through the cursor's record, in either direction.
func (m *Model) selBounds() (from, to int, ok bool) {
	r, cur := m.current()
	if m.selAnchor == nil || !cur {
		return 0, 0, false
	}
	from, okFrom := m.entryIdx[m.selAnchor]
	to, okTo := m.entryIdx[r.entry]
	return min(from, to), max(from, to), okFrom && okTo
}

// selected reports whether e is a record inside the active selection.
func (m *Model) selected(e *Entry) bool {
	from, to, ok := m.selBounds()
	i := m.entryIdx[e]
	return ok && e.Divider == "" && i >= from && i <= to
}

// selection is the visible records of the active selection, oldest first.
// Entries hold consecutive entryIdx values, so the span is one subslice.
func (m *Model) selection() []*Entry {
	from, to, ok := m.selBounds()
	if !ok || len(m.entries) == 0 {
		return nil
	}
	base := m.entryIdx[m.entries[0]]
	return lo.Filter(m.entries[from-base:to-base+1], func(e *Entry, _ int) bool { return m.visible(e) })
}

// yankSelection copies each selected record as text, joined by sep, and ends
// the selection.
// TODO(P3, strata): a whole-buffer selection is hundreds of KiB of OSC 52;
// terminals that cap or drop it still leave the "copied" notice.
func (m *Model) yankSelection(text func(*Entry) string, sep string) tea.Cmd {
	sel := m.selection()
	m.selAnchor = nil
	if len(sel) == 0 {
		m.notice = "nothing selected"
		return nil
	}
	m.notice = fmt.Sprintf("copied %d records", len(sel))
	if len(sel) == 1 {
		m.notice = "copied 1 record"
	}
	return tea.SetClipboard(strings.Join(lo.Map(sel, func(e *Entry, _ int) string { return text(e) }), sep))
}

func (m *Model) yankRecordJSON() tea.Cmd {
	r, ok := m.current()
	if !ok || r.entry.Divider != "" {
		return nil
	}
	m.notice = "copied JSON"
	return tea.SetClipboard(string(r.entry.Rec.JSON()))
}

func describeEntry(e *Entry) string {
	rec := e.Rec
	var b strings.Builder
	fmt.Fprintf(&b, "%s [%s] %s: %s",
		rec.Time.Local().Format("15:04:05.000"),
		rec.Layer,
		rec.Level,
		rec.Message,
	)
	if len(rec.Data) > 0 {
		if t := e.tree(); t != nil {
			b.WriteString("\ndata: ")
			b.WriteString(t.PrettyJSON())
		} else {
			b.WriteString("\ndata: ")
			b.Write(rec.Data)
		}
	}
	if rec.Error != "" {
		b.WriteString("\nerror: ")
		b.WriteString(rec.Error)
	}
	if rec.Stack != "" {
		b.WriteByte('\n')
		b.WriteString(strings.TrimRight(rec.Stack, "\n"))
	}
	return b.String()
}

func (m *Model) setQuery(q string) {
	q = strings.ToLower(q)
	if q != m.query {
		m.query = q
		m.refilter()
	}
}

const wheelStep = 3

// wheel scrolls inside a cursor row taller than the body until its end, then
// moves the viewport by up to [wheelStep] rows. A tall row bounds the step on
// both sides, so it becomes the cursor row and is read through, and the rows
// beside it, which it kept off screen, are never skipped.
func (m *Model) wheel(b tea.MouseButton) {
	dir := 0
	switch b {
	case tea.MouseWheelUp:
		m.follow = false
		if m.lineOff > 0 {
			m.lineOff = max(m.lineOff-wheelStep, 0)
			return
		}
		dir = -1
	case tea.MouseWheelDown:
		if hi := m.maxLineOff(); m.lineOff < hi {
			m.lineOff = min(m.lineOff+wheelStep, hi)
			return
		}
		dir = 1
	default:
		return
	}
	if len(m.rows) == 0 {
		m.offset = 0
		return
	}
	prevOffset := m.offset
	for n := range wheelStep {
		next := m.offset + dir
		if next < 0 || next >= len(m.rows) || (n > 0 && dir < 0 && m.tall(next)) {
			break
		}
		m.offset = next
		if m.tall(next) || (dir > 0 && m.tall(next-1)) {
			break
		}
	}
	from := m.cursor
	m.offset = clamp(m.offset, 0, m.fitting(len(m.rows)-1, -1, 0))
	m.cursor = clamp(m.cursor, m.offset, m.fitting(m.offset, 1, len(m.rows)-1))
	m.fromBelow = m.cursor < from
	if dir < 0 && m.offset < prevOffset && m.offset == m.cursor && m.tall(m.cursor) {
		m.lineOff = m.maxLineOffAt(m.cursor)
	}
	if m.tall(m.cursor) {
		m.stayIn = m.rows[m.cursor].entry // read a tall row through
	}
}

func (m *Model) current() (row, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

// fold is the open flag r folds: its record's on an openable header, its
// node's on a foldable node or stack label; nil on any other row.
func (r row) fold() *bool {
	switch {
	case r.kind == rowHeader && r.entry.openable():
		return &r.entry.Open
	case (r.kind == rowNode || r.kind == rowStackLabel) && r.node.Foldable():
		return &r.node.Open
	}
	return nil
}

// currentFold is the cursor row's [row.fold], or nil.
func (m *Model) currentFold() *bool {
	if r, ok := m.current(); ok {
		return r.fold()
	}
	return nil
}

// toggle opens or closes the record or node under the cursor.
func (m *Model) toggle() {
	if open := m.currentFold(); open != nil {
		*open = !*open
		m.follow, m.dirty = false, true
	}
}

// open opens the closed row under the cursor; it reports whether it did.
func (m *Model) open() bool {
	open := m.currentFold()
	if open == nil || *open {
		return false
	}
	*open = true
	m.follow, m.dirty = false, true
	return true
}

// closeOrParent closes the open row under the cursor, else jumps to its
// parent.
func (m *Model) closeOrParent() {
	r, ok := m.current()
	if !ok {
		return
	}
	if open := r.fold(); open != nil && *open {
		*open = false
		m.follow, m.dirty = false, true
	} else if r.parent > 0 {
		m.follow = false
		m.cursor -= r.parent
		m.offset = min(m.offset, m.cursor)
	}
}

// expandAll opens everything in the record under the cursor, or, when all
// of it is already open, closes it back to its header; it reports whether it
// opened.
func (m *Model) expandAll() bool {
	r, ok := m.current()
	if !ok || r.entry.Divider != "" || !r.entry.openable() {
		return false
	}
	e := r.entry
	m.follow = false
	m.dirty = true
	if e.Open && e.fullyOpen() {
		e.setOpenAll(false)
		return false
	}
	e.setOpenAll(true)
	return true
}

// toggleAll flips [Model.openAll] and opens or closes every record to match,
// keeping the cursor row at its screen position; a cursor inside a closing
// record lands on its header via the rebuild anchor.
func (m *Model) toggleAll() {
	m.openAll = !m.openAll
	for _, e := range m.entries {
		if !e.openable() {
			continue
		}
		if m.openAll {
			e.Open, e.expandPending = true, true
		} else {
			e.setOpenAll(false)
		}
	}
	screenRow := m.cursor - m.offset
	m.rebuild()
	if !m.follow {
		m.offset = max(m.cursor-screenRow, 0)
	}
}

func (m *Model) addRecord(it vmservice.Item) {
	if it.Rec.V > record.SchemaVersion && m.warning == "" {
		m.warning = fmt.Sprintf("record schema v%d is newer than this strata (v%d): update strata", it.Rec.V, record.SchemaVersion)
	}
	if it.Rec.Layer != "" {
		key := strings.ToLower(it.Rec.Layer)
		if _, exists := m.knownLayers[key]; !exists || it.Rec.Color != "" {
			m.knownLayers[key] = layerBadge{
				name:  termsafe.Line(it.Rec.Layer),
				color: it.Rec.Color,
			}
		}
	}
	if it.Restarted && len(m.entries) > 0 {
		m.addEntry(&Entry{Divider: restartedLabel})
	}
	m.addEntry(&Entry{Rec: it.Rec})
}

// addEntry appends e, dropping the oldest entry past [MaxEntries]. Rows are
// patched in place unless a full rebuild is already pending.
func (m *Model) addEntry(e *Entry) {
	if m.openAll && e.openable() {
		e.Open, e.expandPending = true, true
	}
	m.nextSeq++
	m.entryIdx[e] = m.nextSeq
	m.entries = append(m.entries, e)
	if e.Divider == "" {
		m.records++
	}
	if !m.dirty {
		if e.Divider != "" {
			// Defer rendering the divider until a matching record follows it.
			m.dirty = true
		} else if m.visible(e) {
			if m.pendingDivider != nil {
				m.dirty = true
			} else {
				m.rows = m.appendEntryRows(m.rows, e)
			}
		}
	}
	if len(m.entries) <= MaxEntries {
		return
	}
	old := m.entries[0]
	delete(m.entryIdx, old)
	m.entries[0] = nil
	m.entries = m.entries[1:]
	if old == m.selAnchor {
		m.selAnchor = m.entries[0] // the selection loses its oldest record
	}
	if old.Divider == "" {
		m.records--
		m.dropped++
	}
	if m.dirty {
		return
	}
	n := 0
	for n < len(m.rows) && m.rows[n].entry == old {
		n++
	}
	// Never strand a leading orphaned divider after dropping the oldest record.
	for n < len(m.rows) && m.rows[n].kind == rowDivider {
		n++
	}
	if n > 0 {
		clear(m.rows[:n])
		m.rows = m.rows[n:]
		m.cursor -= n
		m.offset -= n
	}
}

func (m *Model) activeFilter() record.Filter {
	return record.Filter{
		MinSeverity: record.Levels[m.level].Severity,
		Layers:      m.layers,
		Query:       m.query,
	}
}

func (m *Model) visible(e *Entry) bool {
	if e.Divider != "" {
		return false
	}
	return m.activeFilter().Match(e.Rec, e.search())
}

func (m *Model) cursorID() (rowID, bool) {
	cur, ok := m.current()
	if !ok {
		return rowID{}, false
	}
	id := rowID{entry: cur.entry, node: cur.node, kind: cur.kind}
	for i := m.cursor - 1; i >= 0 && m.rows[i].entry == cur.entry; i-- {
		if m.rows[i].matchesSlot(id) {
			id.nth++
		}
	}
	return id, true
}

// flush rebuilds the rows when an edit has left them stale.
func (m *Model) flush() {
	if m.dirty {
		m.rebuild()
	}
}

func (m *Model) rebuild() {
	var at *anchor
	if !m.follow {
		if id, ok := m.cursorID(); ok {
			at = &anchor{rowID: id, seq: m.entryIdx[id.entry]}
		} else {
			at = m.lost
		}
	}
	m.lost = nil

	rows := make([]row, 0, len(m.rows))
	seenVisible := false
	m.pendingDivider = nil
	for _, e := range m.entries {
		if e.Divider != "" {
			if seenVisible {
				m.pendingDivider = e
			}
			continue
		}
		if !m.visible(e) {
			continue
		}
		if d := m.pendingDivider; d != nil {
			rows = append(rows, row{kind: rowDivider, entry: d, text: d.Divider, index: -1})
			m.pendingDivider = nil
		}
		seenVisible = true
		rows = m.appendEntryRows(rows, e)
	}
	m.rows = rows
	m.dirty = false

	if at != nil && len(m.rows) > 0 {
		prev := m.cursor
		m.cursor = m.relocateAnchor(*at)
		// A header scrolled above the screen keeps its body rows in view.
		if m.offset > prev {
			m.offset = max(m.offset+m.cursor-prev, m.cursor)
		}
	} else {
		m.lost = at
	}
}

func (m *Model) relocateAnchor(at anchor) int {
	// 1. Exact (entry, node, kind) match, at its ordinal or the group's last.
	last := -1
	for i, r := range m.rows {
		if r.matchesSlot(at.rowID) {
			if at.nth == 0 {
				return i
			}
			at.nth--
			last = i
		}
	}
	if last >= 0 {
		return last
	}
	// 2. Same entry's header row.
	for i, r := range m.rows {
		if r.entry == at.entry && r.kind == rowHeader {
			return i
		}
	}
	// 3. Nearest surviving header at or after anchor's chronological position.
	for i, r := range m.rows {
		if r.kind == rowHeader && m.entryIdx[r.entry] >= at.seq {
			return i
		}
	}
	return len(m.rows) - 1
}

// settle rebuilds pending rows, applies follow and keeps the cursor on screen.
func (m *Model) settle() {
	m.flush()
	if m.follow {
		m.cursor = m.lastHeader()
		if last := len(m.rows) - 1; last > m.cursor && m.tall(last) {
			m.cursor, m.stayIn = last, m.rows[last].entry // its last screenful
		}
		if len(m.rows) > 0 {
			m.offset = m.fitting(len(m.rows)-1, -1, 0)
		}
	}
	m.cursor = clamp(m.cursor, 0, max(len(m.rows)-1, 0))
	m.snapToRecord()
	h := m.bodyHeight()
	// From a header the viewport may scroll down through the record's own
	// rows, leaving the header above the screen; any other row stays on it.
	if m.cursor < m.offset && (!m.onHeader() || m.offset > m.recordEnd(m.cursor)) {
		m.offset = m.cursor
	}
	m.settleLine()
	if !m.wrap {
		if m.cursor >= m.offset+h {
			m.offset = m.cursor - h + 1
		}
		m.offset = clamp(m.offset, 0, max(len(m.rows)-h, 0))
		return
	}
	// Under soft-wrap, the offset is the earliest row at or after m.offset from
	// which the wrapped lines through m.cursor fit inside h physical lines.
	// Walking back from the cursor wraps at most a screenful of rows, however
	// far the cursor jumped.
	m.offset = clamp(m.offset, 0, max(len(m.rows)-1, 0))
	if m.offset >= m.cursor {
		return
	}
	m.offset = m.fitting(m.cursor, -1, m.offset)
}

// settleLine keeps lineOff on the logical cursor row (identified by rowID so
// sibling folds and rebuilds do not reset it): a row reached by stepping up
// opens at its last screenful, any other new row at its first line. While
// following, the last row stays at its last screenful.
// FIXME(P3, strata): lineOff drops to 0 when the cursor row leaves the visible
// rows and returns (a full L cycle, or a filter typed and erased).
func (m *Model) settleLine() {
	id, _ := m.cursorID()
	if id != m.lineID {
		m.lineOff = 0
		if m.fromBelow {
			m.lineOff = m.maxLineOff()
		}
	}
	m.lineID, m.fromBelow = id, false
	hi := m.maxLineOff()
	if m.follow {
		m.lineOff = hi
	}
	m.lineOff = clamp(m.lineOff, 0, hi)
}

// tall reports whether row i wraps to more lines than the body holds.
func (m *Model) tall(i int) bool {
	return m.wrap && len(m.wrappedLines(i)) > m.bodyHeight()
}

// maxLineOff is the last valid lineOff for the cursor row while it is on screen.
func (m *Model) maxLineOff() int {
	if m.offset > m.cursor || m.cursor < 0 || m.cursor >= len(m.rows) {
		return 0
	}
	return m.maxLineOffAt(m.cursor)
}

// fitting walks from row from by step (-1 up, +1 down) to at most row bound
// and returns the farthest row whose wrapped lines, counted from row from,
// fit in the body; from alone always fits.
func (m *Model) fitting(from, step, bound int) int {
	h := m.bodyHeight()
	if !m.wrap || m.width <= 0 {
		return clamp(from+step*(h-1), min(from, bound), max(from, bound))
	}
	at, lines := from, len(m.wrappedLines(from))
	for (bound-at)*step > 0 {
		next := len(m.wrappedLines(at + step))
		if lines+next > h {
			break
		}
		lines += next
		at += step
	}
	return at
}

func (m *Model) bodyHeight() int {
	h := m.height - 1 // bottom status bar
	if m.filtering {
		h--
	}
	if m.layering {
		h--
	}
	if m.showHelp {
		h--
	}
	return max(h, 1)
}

func (m *Model) appendEntryRows(rows []row, e *Entry) []row {
	if e.Divider != "" {
		return append(rows, row{kind: rowDivider, entry: e, text: e.Divider, index: -1})
	}
	headerIdx := len(rows)
	rows = append(rows, row{kind: rowHeader, entry: e, index: -1})
	if !e.Open {
		return rows
	}
	if e.expandPending {
		e.setOpenAll(true)
	}
	child := func(kind rowKind, text string, parent int) row {
		text = termsafe.Line(strings.TrimSuffix(text, "\r"))
		return row{kind: kind, entry: e, text: text, index: -1, parent: len(rows) - parent}
	}
	if caller := e.Rec.Caller(); caller != "" {
		rows = append(rows, child(rowCaller, caller, headerIdx))
	}
	if _, rest, ok := strings.Cut(e.Rec.Message, "\n"); ok {
		for line := range strings.SplitSeq(rest, "\n") {
			rows = append(rows, child(rowText, line, headerIdx))
		}
	}
	if len(e.Rec.Data) > 0 {
		if t := e.tree(); t != nil {
			rows = appendTree(rows, e, t, 0, headerIdx)
		} else {
			rows = append(rows, child(rowText, string(e.Rec.Data), headerIdx))
		}
	}
	if e.Rec.Error != "" {
		labelIdx := len(rows)
		rows = append(rows, child(rowErrorLabel, "Error:", headerIdx))
		for line := range strings.SplitSeq(e.Rec.Error, "\n") {
			rows = append(rows, child(rowErrorText, line, labelIdx))
		}
	}
	if s := e.stackNode(); s != nil {
		labelIdx := len(rows)
		r := child(rowStackLabel, "Stack Trace:", headerIdx)
		r.node = s
		rows = append(rows, r)
		if s.Open {
			for _, line := range s.Children {
				rows = append(rows, child(rowStackLine, line.Literal, labelIdx))
			}
		}
	}
	return rows
}

func appendTree(rows []row, e *Entry, n *tree.Node, depth, parent int) []row {
	if !n.Open {
		return rows
	}
	for i, c := range n.Children {
		index := -1
		if n.Kind == tree.Array {
			index = i
		}
		self := len(rows)
		rows = append(rows, row{kind: rowNode, entry: e, node: c, depth: depth, index: index, parent: self - parent})
		if len(c.Lines) > 1 && c.Open {
			for _, line := range c.Lines {
				rows = append(rows, row{
					kind:   rowScalarLine,
					entry:  e,
					node:   c,
					text:   line,
					depth:  depth + 1,
					index:  -1,
					parent: len(rows) - self,
				})
			}
		}
		rows = appendTree(rows, e, c, depth+1, self)
	}
	return rows
}

// openable reports whether e carries structured body sections beyond its
// one-line message and caller metadata.
func (e *Entry) openable() bool {
	r := e.Rec
	return e.Divider == "" &&
		(len(r.Data) > 0 || r.Error != "" || r.Stack != "" || strings.Contains(r.Message, "\n"))
}

func (e *Entry) tree() *tree.Node {
	if e.Tree == nil && !e.parseErr && len(e.Rec.Data) > 0 {
		t, err := tree.Parse(e.Rec.Data)
		if err != nil {
			e.parseErr = true
			return nil
		}
		e.Tree = t
	}
	return e.Tree
}

func (e *Entry) preview() string {
	if !e.previewDone {
		e.previewDone = true
		if t := e.tree(); t != nil {
			e.previewText = t.VitalPreview()
		}
	}
	return e.previewText
}

// stackNode is the stack trace as one closed node whose children are its
// lines.
func (e *Entry) stackNode() *tree.Node {
	if e.stack == nil && e.Rec.Stack != "" {
		s := &tree.Node{Key: "Stack Trace", Kind: tree.Array}
		for line := range strings.SplitSeq(strings.TrimRight(e.Rec.Stack, "\n"), "\n") {
			s.Children = append(s.Children, &tree.Node{
				Kind:    tree.Scalar,
				Literal: termsafe.Line(strings.TrimSuffix(line, "\r")),
			})
		}
		e.stack = s
	}
	return e.stack
}

// setOpenAll opens e and every node beneath it, or closes it back to its
// header with the data root left open for the next single-level open.
// Closing leaves never-parsed data and stack unparsed.
func (e *Entry) setOpenAll(open bool) {
	e.Open, e.expandPending = open, false
	t, s := e.Tree, e.stack
	if open {
		t, s = e.tree(), e.stackNode()
	}
	if t != nil {
		t.SetOpenAll(open)
		t.Open = true
	}
	if s != nil {
		s.Open = open
	}
}

func (e *Entry) fullyOpen() bool {
	if t := e.tree(); t != nil && !allOpen(t) {
		return false
	}
	if s := e.stackNode(); s != nil && !s.Open {
		return false
	}
	return true
}

func allOpen(n *tree.Node) bool {
	if n.Foldable() && !n.Open {
		return false
	}
	for _, c := range n.Children {
		if !allOpen(c) {
			return false
		}
	}
	return true
}

func (e *Entry) search() string {
	if e.haystack == "" {
		e.haystack = e.Rec.Haystack()
	}
	return e.haystack
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	var b strings.Builder
	h := m.bodyHeight()
	used := 0
	if len(m.rows) == 0 {
		b.WriteString(m.truncate(dimStyle.Render(termsafe.Line(m.emptyText()))))
		b.WriteByte('\n')
		used = 1
	} else {
		for i := m.offset; i < len(m.rows) && used < h; i++ {
			lines := m.wrappedLines(i)
			if i == m.cursor {
				lines = lines[min(m.lineOff, len(lines)):]
			}
			for _, line := range lines {
				if used >= h {
					break
				}
				b.WriteString(line)
				b.WriteByte('\n')
				used++
			}
		}
	}
	for used < h {
		b.WriteByte('\n')
		used++
	}
	if m.layering {
		b.WriteString(m.truncate(m.layerBarView()))
		b.WriteByte('\n')
	}
	if m.filtering {
		b.WriteString(m.truncate(m.filter.View()))
		b.WriteByte('\n')
	}
	if m.showHelp {
		b.WriteString(m.truncate(dimStyle.Render(helpLine)))
		b.WriteByte('\n')
	}
	b.WriteString(statusStyle.Width(m.width).Render(m.truncate(m.statusText())))

	v := tea.NewView(b.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// TODO(P3, strata): at ~213 columns the help line truncates below that
// width, hiding "v select" and later keys; wrap it over several lines.
//
// selMark is a selected row's gutter mark: narrow in every terminal, unlike
// the East Asian ambiguous-width block elements such as ▌.
const selMark = "❚"

const helpLine = " ↑↓ move · →← level · Enter all · Tab/S-Tab next · PgUp/PgDn page · Esc out · / filter · n/N match · f/F layer · L level · End follow · Home top · E every · w wrap · y/Y copy · v select · c clear · ? help · q quit"

func (m *Model) wrappedLines(i int) []string {
	s := m.renderRow(i)
	if !m.wrap || m.width <= 0 {
		return []string{m.truncate(s)}
	}
	if i == m.cursor && m.cursorWrap.wrap && m.cursorWrap.width == m.width && m.cursorWrap.in == s {
		return m.cursorWrap.out
	}
	// TODO(P3, strata): continuation lines start at column 0 with no gutter,
	// so neither the cursor nor selMark shows how tall a wrapped row is.
	// Each wrapped line must carry its own style: View drops the leading lines
	// of a tall row, and ansi.Wrap opens a style only on the first.
	wrapped := lipgloss.Wrap(s, m.width, "/?&=-_,.:;")
	parts := strings.Split(wrapped, "\n")
	for idx, p := range parts {
		parts[idx] = m.truncate(p)
	}
	if i == m.cursor {
		m.cursorWrap = wrapMemo{in: s, width: m.width, wrap: true, out: parts}
	}
	return parts
}

func (m *Model) sortedLayers() []layerBadge {
	return lo.Map(slices.Sorted(maps.Keys(m.knownLayers)), func(k string, _ int) layerBadge { return m.knownLayers[k] })
}

func (m *Model) layerBarView() string {
	list := m.sortedLayers()
	if len(list) == 0 {
		return dimStyle.Render(" layers: none seen yet (Esc to close)")
	}
	var parts []string
	for i, l := range list {
		lower := strings.ToLower(l.name)
		active := len(m.layers) == 0 || m.layers[lower]
		check := " "
		if len(m.layers) > 0 && m.layers[lower] {
			check = "✓"
		}
		prefix := ""
		if i < 9 {
			prefix = fmt.Sprintf("%d:", i+1)
		}
		style := dimStyle
		if active {
			style = badgeStyle(l.name, l.color).UnsetBold()
		}
		chip := fmt.Sprintf("%s[%s]%s", prefix, check, style.Render(" "+l.name+" "))
		if i == m.layerCursor {
			chip = m.th.cursor.Render("▸") + chip
		}
		parts = append(parts, chip)
	}
	return " layers: " + strings.Join(parts, " ") + dimStyle.Render("  (←/→ move · 1-9/Space toggle · a all · Enter done)")
}

func (m *Model) truncate(s string) string {
	if m.width <= 0 {
		return s
	}
	return ansi.Truncate(s, m.width, "…")
}

func (m *Model) emptyText() string {
	switch {
	case m.records > 0:
		return "no records match"
	case m.state == Connected:
		return "connected, no records yet"
	case m.state == Replaying:
		return "no records in " + m.target
	default:
		return "waiting for " + m.target
	}
}

func (m *Model) statusText() string {
	parts := make([]string, 0, 10)
	if m.notice != "" {
		parts = append(parts, m.notice)
	}
	if m.selAnchor != nil {
		parts = append(parts, fmt.Sprintf("%d selected", len(m.selection())))
	}
	if hi := m.maxLineOff(); hi > 0 {
		h := m.bodyHeight()
		parts = append(parts, fmt.Sprintf("line %d-%d/%d", m.lineOff+1, m.lineOff+h, hi+h))
	}
	parts = append(parts, termsafe.Line(m.stateText()), fmt.Sprintf("%d records", m.records))
	if m.dropped > 0 {
		parts = append(parts, fmt.Sprintf("dropped %d", m.dropped))
	}
	if m.malformed > 0 {
		parts = append(parts, fmt.Sprintf("malformed %d", m.malformed))
	}
	parts = append(parts, "≥"+record.Levels[m.level].Name)
	if len(m.layers) > 0 {
		names := slices.Sorted(maps.Keys(m.layers))
		parts = append(parts, "layers:"+strings.Join(names, ","))
	}
	if m.query != "" && !m.filtering {
		parts = append(parts, "/"+termsafe.Line(m.query))
	}
	if m.wrap {
		parts = append(parts, "wrap")
	}
	if m.openAll {
		parts = append(parts, "expanded")
	}
	if m.follow && !m.replay {
		parts = append(parts, "following")
	}
	if cur, ok := m.current(); ok && cur.entry.Divider == "" {
		if caller := cur.entry.Rec.Caller(); caller != "" {
			parts = append(parts, caller)
		}
	}
	if m.warning != "" {
		parts = append(parts, m.warning)
	}
	if !m.showHelp {
		parts = append(parts, "? help")
	}
	return " " + strings.Join(parts, " · ") + " "
}

func (m *Model) stateText() string {
	switch m.state {
	case Connected:
		return "connected"
	case Disconnected:
		return "disconnected: " + m.stateDetail
	case Replaying:
		return "replay: " + m.stateDetail
	default:
		return "waiting for " + m.stateDetail
	}
}

func (m *Model) renderRow(i int) string {
	r := m.rows[i]
	gutter := "  "
	switch {
	case i == m.cursor:
		gutter = m.th.cursor.Render("❯ ")
	case m.selected(r.entry):
		// TODO(P3, strata): the cursor row never shows selMark, so a
		// one-record selection is marked only by the status count.
		gutter = m.th.cursor.Render(selMark) + " "
	}
	const indent = "    "
	switch r.kind {
	case rowHeader:
		return gutter + m.renderHeader(r.entry)
	case rowDivider:
		line := "── " + termsafe.Line(r.text) + " "
		return gutter + dimStyle.Render(line+strings.Repeat("─", max(m.width-ansi.StringWidth(line)-2, 0)))
	case rowCaller:
		return gutter + indent + dimStyle.Render("at "+r.text)
	case rowText:
		return gutter + indent + m.highlight(r.text, lipgloss.NewStyle())
	case rowErrorLabel:
		return gutter + indent + m.th.err.Bold(true).Render(r.text)
	case rowErrorText:
		return gutter + indent + "  " + m.highlight(r.text, m.th.err)
	case rowStackLabel:
		return gutter + indent + marker(r.node.Foldable(), r.node.Open) + m.th.err.Render(r.text) + closedSummary(r.node)
	case rowStackLine:
		return gutter + indent + "    " + m.highlight(r.text, dimStyle)
	case rowNode:
		return gutter + indent + strings.Repeat("  ", r.depth) + marker(r.node.Foldable(), r.node.Open) + m.nodeLabel(r) + m.nodeValue(r.node)
	case rowScalarLine:
		return gutter + indent + strings.Repeat("  ", r.depth) + "  " + m.highlight(r.text, m.th.str)
	}
	return gutter
}

func (m *Model) renderHeader(e *Entry) string {
	r := e.Rec
	badge := badgeStyle(r.Layer, r.Color)
	isoTag := ""
	if r.IsolateName != "" && r.IsolateName != "main" {
		isoTag = " " + dimStyle.Render("@"+termsafe.Line(r.IsolateName))
	}
	level := "[" + termsafe.Line(r.Level) + "]"
	if style, ok := m.th.level(r.Severity); ok {
		level = style.Render(level)
	}
	msg := m.highlight(r.FirstLine(), lipgloss.NewStyle())
	tail := ""
	if !e.Open {
		if errText := r.InlineError(); errText != "" {
			tail += "  " + m.highlight("✗ "+errText, m.th.err)
		} else if prev := e.preview(); prev != "" {
			tail += "  " + dimStyle.Render(prev)
		}
	}
	return marker(e.openable(), e.Open) + badge.Render(" "+termsafe.Line(r.Layer)+" ") + isoTag + " " + level + " " +
		dimStyle.Render(r.Time.Local().Format("15:04:05.000")) + " " + msg + tail
}

// marker is a header or tree row's disclosure glyph: ▾ open, ▸ closed.
func marker(foldable, open bool) string {
	switch {
	case !foldable:
		return "  "
	case open:
		return "▾ "
	default:
		return "▸ "
	}
}

func (m *Model) nodeLabel(r row) string {
	if r.index >= 0 {
		return dimStyle.Render(fmt.Sprintf("%d: ", r.index))
	}
	return m.highlight(r.node.Key, m.th.key) + ": "
}

// closedSummary is " {…} N keys" and the like after a closed node's label;
// an open node shows its children instead, so nothing.
func closedSummary(n *tree.Node) string {
	if n.Open && n.Foldable() {
		return ""
	}
	return " " + dimStyle.Render(n.Summary())
}

// nodeValue follows a node's label; an open container or multi-line string
// shows nothing, its rows below already show the content.
func (m *Model) nodeValue(n *tree.Node) string {
	switch {
	case n.Open && n.Foldable():
		return ""
	case n.Kind != tree.Scalar:
		return dimStyle.Render(n.Summary())
	case len(n.Lines) > 1:
		count := dimStyle.Render(fmt.Sprintf("(%d lines)", len(n.Lines)))
		return m.highlight(`"`+n.Lines[0]+` …"`, m.th.str) + " " + count
	case n.IsString:
		return m.highlight(n.Literal, m.th.str)
	case n.Literal == "true" || n.Literal == "false" || n.Literal == "null":
		return m.th.literal.Render(n.Literal)
	default:
		return m.highlight(n.Literal, lipgloss.NewStyle())
	}
}

func (m *Model) highlight(text string, base lipgloss.Style) string {
	if m.query == "" || text == "" {
		return base.Render(text)
	}
	lower := strings.ToLower(text)
	// Fast path when no match or Unicode lowercasing changed byte lengths.
	if !strings.Contains(lower, m.query) || len(lower) != len(text) {
		return base.Render(text)
	}
	hitStyle := base.Inherit(matchStyle)
	var b strings.Builder
	start := 0
	for {
		idx := strings.Index(lower[start:], m.query)
		if idx < 0 {
			break
		}
		pos := start + idx
		if pos > start {
			b.WriteString(base.Render(text[start:pos]))
		}
		end := pos + len(m.query)
		b.WriteString(hitStyle.Render(text[pos:end]))
		start = end
	}
	if start < len(text) {
		b.WriteString(base.Render(text[start:]))
	}
	return b.String()
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }
