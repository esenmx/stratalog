package ui

import "github.com/esenmx/stratalog/tools/strata/tree"

// Records-first navigation. On a record header (or divider) the movement
// keys act on whole records: ↑/↓ step between headers, →/← open or close one
// depth level, and → at full depth steps onto the first expandable row
// inside; Enter/Space expand or collapse the whole record. Inside, the same
// keys act on single rows; Esc returns to the header. Tab/Shift+Tab jump
// between expandable rows anywhere. The cursor may rest on a body row only
// while it stays inside the record it entered — see [Model.snapToRecord].

// onHeader reports whether the cursor row is a record header or divider.
func (m *Model) onHeader() bool {
	r, ok := m.current()
	return !ok || r.kind == rowHeader || r.kind == rowDivider
}

// insideEntry is the record whose body row the cursor rests on, or nil.
func (m *Model) insideEntry() *Entry {
	if m.onHeader() {
		return nil
	}
	return m.rows[m.cursor].entry
}

// headerOf is the header row of the record holding row i; a divider is its
// own header.
func (m *Model) headerOf(i int) int {
	for i > 0 && m.rows[i].kind != rowHeader && m.rows[i].kind != rowDivider {
		i--
	}
	return i
}

// recordEnd is the last row of the record holding row i.
func (m *Model) recordEnd(i int) int {
	if i < 0 || i >= len(m.rows) {
		return i
	}
	e := m.rows[i].entry
	for i+1 < len(m.rows) && m.rows[i+1].entry == e {
		i++
	}
	return i
}

// lastHeader is the last record header, or the last row when none exists.
func (m *Model) lastHeader() int {
	if len(m.rows) == 0 {
		return 0
	}
	return m.headerOf(len(m.rows) - 1)
}

// snapToRecord moves a cursor resting on a body row back to its record's
// header unless that record is [Model.stayIn], the one the cursor was inside
// before this update or stepped into with → or Tab.
func (m *Model) snapToRecord() {
	if e := m.insideEntry(); e != nil && e != m.stayIn {
		m.cursor = m.headerOf(m.cursor)
	}
}

// reveal scrolls the cursor's record into view after it opens or the cursor
// jumps to it: as much of its tail as fits, never its header off the top.
func (m *Model) reveal() {
	if m.dirty {
		m.rebuild()
	}
	if len(m.rows) == 0 {
		return
	}
	end := m.recordEnd(m.cursor)
	m.offset = min(max(m.offset, m.fitting(end, -1, 0)), m.cursor)
	m.lineOff = 0
}

// stepRecord moves from a header one record by dir. Before leaving, it
// scrolls through the record's own lines: the header's wrapped lines, then
// rows below the screen (down) or the header above it (up). A wrapped row
// taller than the screen takes the cursor, which reads it line by line.
func (m *Model) stepRecord(dir int) {
	if len(m.rows) == 0 {
		return
	}
	if dir < 0 {
		m.follow = false
		switch {
		case m.lineOff > 0:
			m.lineOff--
		case m.offset == m.cursor+1 && m.tall(m.cursor):
			m.offset, m.lineOff = m.cursor, m.maxLineOffAt(m.cursor) // the header's last screenful
		case m.offset > m.cursor && m.tall(m.offset-1):
			m.enterTall(m.offset-1, true)
		case m.offset > m.cursor:
			m.offset--
		case m.jumpRecord(-1):
			m.landFromBelow()
		}
		return
	}
	end := m.recordEnd(m.cursor)
	if m.lineOff < m.maxLineOff() {
		m.lineOff++
		return
	}
	cut, overflow, tall := m.cutRow(end)
	switch {
	case !overflow:
		if m.jumpRecord(1) {
			m.reveal()
		}
	case tall:
		m.enterTall(cut, false)
	default:
		m.offset++
		m.lineOff = 0
	}
}

// cutRow returns the first row from the viewport top through end that does
// not fit on screen, whether any overflowed, and whether that row itself is
// taller than the body.
func (m *Model) cutRow(end int) (cut int, overflow, tall bool) {
	h := m.bodyHeight()
	if !m.wrap || m.width <= 0 {
		if end-m.offset+1 <= h {
			return end, false, false
		}
		return m.offset + h, true, false
	}
	used := 0
	for i := m.offset; i <= end; i++ {
		n := len(m.wrappedLines(i))
		if i == m.cursor {
			n -= min(m.lineOff, n)
		}
		if used += n; used > h {
			return i, true, n > h
		}
	}
	return end, false, false
}

// enterTall moves the cursor onto tall row i of its record to read it
// through, from its last screenful when fromBelow.
func (m *Model) enterTall(i int, fromBelow bool) {
	m.cursor, m.stayIn, m.fromBelow = i, m.rows[i].entry, fromBelow
}

// landFromBelow shows the record the cursor just stepped up onto: whole,
// when it fits on screen, else its tail, so stepping up again reads it
// upward line by line — a tall last row takes the cursor at its last
// screenful.
func (m *Model) landFromBelow() {
	if m.dirty {
		m.rebuild()
	}
	end := m.recordEnd(m.cursor)
	switch start := m.fitting(end, -1, m.cursor); {
	case start == m.cursor:
		m.reveal()
		m.fromBelow = true // a tall header opens at its last screenful
	case m.tall(end):
		m.enterTall(end, true)
	default:
		m.offset, m.lineOff = start, 0
	}
}

// pageRecords moves about delta lines from a header by repeating single
// [Model.step]s, so a page never skips a line a step would show: it stops
// once the cursor or the viewport has travelled |delta| lines, or nothing
// moves.
func (m *Model) pageRecords(delta int) {
	dir, budget := 1, delta
	if delta < 0 {
		dir, budget = -1, -delta
	}
	for spent := 0; spent < budget; {
		before := m.nav
		m.step(dir)
		m.settle()
		var moved int
		switch {
		case m.offset != before.offset:
			moved = m.linesBetween(before.offset, m.offset, budget+1)
		case m.cursor != before.cursor:
			from := before.cursor
			if before.offset > before.cursor {
				from = m.recordEnd(before.cursor)
			}
			moved = m.linesBetween(from, m.cursor, budget+1)
		default:
			moved = abs(m.lineOff - before.lineOff)
		}
		switch {
		case moved == 0:
			return
		case spent > 0 && spent+moved > budget:
			m.nav = before // the next page starts here, nothing skipped
			return
		case m.cursor != before.cursor && m.tall(m.cursor):
			return // a tall row takes the cursor and the page
		}
		spent += moved
	}
}

// linesBetween is the wrapped line count of the rows from the lower of a
// and b up to the higher, capped at limit.
func (m *Model) linesBetween(a, b, limit int) int {
	if !m.wrap || m.width <= 0 {
		return min(abs(b-a), limit)
	}
	n := 0
	for i := min(a, b); i < max(a, b) && n < limit; i++ {
		n += len(m.wrappedLines(i))
	}
	return n
}

func abs(v int) int { return max(v, -v) }

// maxLineOffAt is the last valid lineOff for row i.
func (m *Model) maxLineOffAt(i int) int {
	if !m.wrap {
		return 0
	}
	return max(len(m.wrappedLines(i))-m.bodyHeight(), 0)
}

// deepen opens the cursor record one level: the record itself when closed,
// else every closed foldable row at its shallowest such depth. It reports
// whether anything opened.
func (m *Model) deepen() bool {
	r, ok := m.current()
	if !ok || r.kind != rowHeader {
		return false
	}
	e := r.entry
	opened := false
	if !e.Open {
		e.Open = e.openable()
		opened = e.Open
	} else {
		frontier := m.foldRows(e, func(n *tree.Node) bool { return !n.Open }, func(a, b int) bool { return a < b })
		for _, n := range frontier {
			n.Open = true
		}
		opened = len(frontier) > 0
	}
	if opened {
		m.follow, m.dirty = false, true
	}
	return opened
}

// shallow closes the cursor record's deepest open level, resetting
// everything beneath it, or the record itself once nothing inside is open.
func (m *Model) shallow() {
	r, ok := m.current()
	if !ok || r.kind != rowHeader || !r.entry.Open {
		return
	}
	e := r.entry
	deepest := m.foldRows(e, func(n *tree.Node) bool { return n.Open }, func(a, b int) bool { return a > b })
	if len(deepest) == 0 {
		e.setOpenAll(false)
	}
	for _, n := range deepest {
		n.SetOpenAll(false)
	}
	m.follow, m.dirty = false, true // after foldRows, whose rebuild clears dirty
}

// foldRows returns the foldable nodes on e's visible rows matching want, at
// the depth that wins under better (shallowest or deepest).
func (m *Model) foldRows(e *Entry, want func(*tree.Node) bool, better func(a, b int) bool) []*tree.Node {
	if m.dirty {
		m.rebuild()
	}
	var out []*tree.Node
	depth := 0
	for i := m.cursor + 1; i < len(m.rows) && m.rows[i].entry == e; i++ {
		r := m.rows[i]
		if r.kind != rowNode && r.kind != rowStackLabel || !r.node.Foldable() || !want(r.node) {
			continue
		}
		switch {
		case len(out) == 0 || better(r.depth, depth):
			out, depth = []*tree.Node{r.node}, r.depth
		case r.depth == depth:
			out = append(out, r.node)
		}
	}
	return out
}

// expandable reports whether row i opens and closes: an openable record
// header, or a foldable node (object, array, multi-line string, stack).
func (m *Model) expandable(i int) bool {
	switch r := m.rows[i]; r.kind {
	case rowHeader:
		return r.entry.openable()
	case rowNode, rowStackLabel:
		return r.node.Foldable()
	}
	return false
}

// jumpExpandable moves the cursor to the next (dir 1) or previous (-1)
// expandable visible row, record header or nested node alike.
func (m *Model) jumpExpandable(dir int) {
	if m.dirty {
		m.rebuild()
	}
	for i := m.cursor + dir; i >= 0 && i < len(m.rows); i += dir {
		if m.expandable(i) {
			m.land(i)
			return
		}
	}
}

// land puts the cursor on row i: a header with its record revealed, a body
// row as the record the cursor is inside.
func (m *Model) land(i int) {
	m.cursor, m.lineOff, m.follow = i, 0, false
	if m.onHeader() {
		m.stayIn = nil
		m.reveal()
		return
	}
	m.stayIn = m.rows[i].entry
}

// within reports whether row j lies under row i: i is one of its ancestors.
func (m *Model) within(j, i int) bool {
	for j > i && m.rows[j].parent > 0 {
		j -= m.rows[j].parent
	}
	return j == i
}

// descend moves the cursor from an open row into what it holds: the first
// expandable row beneath it, else its first row. It reports whether it moved.
func (m *Model) descend() bool {
	if m.dirty {
		m.rebuild()
	}
	i := m.cursor
	if i+1 >= len(m.rows) || !m.within(i+1, i) {
		return false
	}
	to := i + 1
	for j := i + 1; j < len(m.rows) && m.within(j, i); j++ {
		if m.expandable(j) {
			to = j
			break
		}
	}
	m.land(to)
	return true
}

// exitRecord returns the cursor from a body row to its record's header.
func (m *Model) exitRecord() bool {
	if m.insideEntry() == nil {
		return false
	}
	m.cursor = m.headerOf(m.cursor)
	m.offset = min(m.offset, m.cursor)
	m.stayIn = nil
	return true
}
