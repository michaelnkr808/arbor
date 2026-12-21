package sqlread

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	maxDepth      = 24
	maxPayload    = 64 << 20
	maxWAL        = 64 << 20
	maxCacheBytes = 32 << 20
	maxTries      = 3
	walHeaderSize = 32
	frameHeadSize = 24
)

var ErrCorrupt = errors.New("not a readable SQLite database")

var ErrNoTable = errors.New("no such table")

var ErrChanged = errors.New("the database kept changing while it was read")

type DB struct {
	f        *os.File
	wal      []byte
	frames   map[uint32]int64
	pageSize int
	usable   int
	pages    uint32
	cache    map[uint32][]byte
	cached   int
	at       string
}

func Open(path string) (d *DB, err error) {
	defer func() {
		if recover() != nil {
			d, err = nil, ErrCorrupt
		}
	}()
	return openFile(path)
}

func openFile(path string) (*DB, error) {
	at := state(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	d := &DB{f: f, cache: map[uint32][]byte{}, at: at}
	if err := d.readHeader(); err != nil {
		f.Close()
		return nil, err
	}
	if err := d.readWAL(path + "-wal"); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Close() {
	d.f.Close()
}

func Read(path string, fn func(d *DB) error) error {
	for range maxTries {
		before := state(path)
		d, err := Open(path)
		if err != nil {
			if before != "" && state(path) != before {
				continue
			}
			return err
		}
		err = guarded(func() error { return fn(d) })
		same := d.at != "" && state(path) == d.at
		d.Close()
		if same {
			return err
		}
	}
	return ErrChanged
}

func guarded(fn func() error) (err error) {
	defer func() {
		if recover() != nil {
			err = ErrCorrupt
		}
	}()
	return fn()
}

func state(path string) string {
	main := fileStamp(path)
	if main == "" {
		return ""
	}
	w, err := os.Open(path + "-wal")
	if err != nil {
		return main + ";-"
	}
	defer w.Close()
	var head [walHeaderSize]byte
	n, _ := io.ReadFull(w, head[:])
	return main + ";" + hex.EncodeToString(head[:n])
}

func Stamp(path string) string {
	at := state(path)
	if at == "" {
		return ""
	}
	wal := fileStamp(path + "-wal")
	if wal == "" {
		wal = "-"
	}
	return at + ";" + wal
}

func fileStamp(path string) string {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return strconv.FormatInt(st.Size(), 10) + "@" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
}

func (d *DB) readHeader() error {
	st, err := d.f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return ErrCorrupt
	}
	var h [100]byte
	if _, err := d.f.ReadAt(h[:], 0); err != nil {
		return ErrCorrupt
	}
	if string(h[:16]) != "SQLite format 3\x00" {
		return ErrCorrupt
	}
	size := int(binary.BigEndian.Uint16(h[16:]))
	if size == 1 {
		size = 65536
	}
	if size < 512 || size&(size-1) != 0 {
		return ErrCorrupt
	}
	d.pageSize = size
	d.usable = size - int(h[20])
	if d.usable < 480 {
		return ErrCorrupt
	}
	d.pages = uint32(st.Size() / int64(size))
	if n := binary.BigEndian.Uint32(h[28:]); n != 0 && binary.BigEndian.Uint32(h[92:]) == binary.BigEndian.Uint32(h[24:]) {
		d.pages = n
	}
	return nil
}

func (d *DB) readWAL(path string) error {
	w, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st, err := w.Stat()
	defer w.Close()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxWAL {
		return ErrCorrupt
	}
	if st.Size() < walHeaderSize {
		return nil
	}
	data := make([]byte, st.Size())
	n, err := io.ReadFull(io.NewSectionReader(w, 0, st.Size()), data)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrCorrupt
	}
	data = data[:n]
	if len(data) < walHeaderSize {
		return nil
	}
	frames, pages, ok := walFrames(data, d.pageSize)
	if !ok || len(frames) == 0 {
		return nil
	}
	d.wal, d.frames, d.pages = data, frames, pages
	return nil
}

func walFrames(data []byte, pageSize int) (map[uint32]int64, uint32, bool) {
	magic := binary.BigEndian.Uint32(data)
	if magic != 0x377f0682 && magic != 0x377f0683 {
		return nil, 0, false
	}
	big := magic&1 == 1
	if int(binary.BigEndian.Uint32(data[8:])) != pageSize {
		return nil, 0, false
	}
	s0, s1 := walSum(big, data[:24], 0, 0)
	if s0 != binary.BigEndian.Uint32(data[24:]) || s1 != binary.BigEndian.Uint32(data[28:]) {
		return nil, 0, false
	}
	salt := data[16:24]
	committed := map[uint32]int64{}
	pending := map[uint32]int64{}
	var pages uint32
	for off := walHeaderSize; off+frameHeadSize+pageSize <= len(data); off += frameHeadSize + pageSize {
		fh := data[off : off+frameHeadSize]
		if string(fh[8:16]) != string(salt) {
			break
		}
		s0, s1 = walSum(big, fh[:8], s0, s1)
		s0, s1 = walSum(big, data[off+frameHeadSize:off+frameHeadSize+pageSize], s0, s1)
		if s0 != binary.BigEndian.Uint32(fh[16:]) || s1 != binary.BigEndian.Uint32(fh[20:]) {
			break
		}
		pg := binary.BigEndian.Uint32(fh)
		if pg == 0 {
			break
		}
		pending[pg] = int64(off + frameHeadSize)
		if size := binary.BigEndian.Uint32(fh[4:]); size != 0 {
			for k, v := range pending {
				committed[k] = v
			}
			clear(pending)
			pages = size
		}
	}
	return committed, pages, true
}

func walSum(big bool, b []byte, s0, s1 uint32) (uint32, uint32) {
	order := binary.ByteOrder(binary.LittleEndian)
	if big {
		order = binary.BigEndian
	}
	for i := 0; i+8 <= len(b); i += 8 {
		s0 += order.Uint32(b[i:]) + s1
		s1 += order.Uint32(b[i+4:]) + s0
	}
	return s0, s1
}

func (d *DB) page(n uint32) ([]byte, error) {
	if n == 0 || n > d.pages {
		return nil, ErrCorrupt
	}
	if p, ok := d.cache[n]; ok {
		return p, nil
	}
	if off, ok := d.frames[n]; ok {
		if off < 0 || off+int64(d.pageSize) > int64(len(d.wal)) {
			return nil, ErrCorrupt
		}
		return d.wal[off : off+int64(d.pageSize)], nil
	}
	p := make([]byte, d.pageSize)
	if _, err := d.f.ReadAt(p, int64(n-1)*int64(d.pageSize)); err != nil {
		return nil, ErrCorrupt
	}
	if d.cached+len(p) <= maxCacheBytes {
		d.cache[n] = p
		d.cached += len(p)
	}
	return p, nil
}

func varint(b []byte) (uint64, int) {
	var v uint64
	for i := 0; i < 9 && i < len(b); i++ {
		if i == 8 {
			return v<<8 | uint64(b[i]), 9
		}
		v = v<<7 | uint64(b[i]&0x7f)
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}

type node struct {
	data  []byte
	leaf  bool
	cells []int
	right uint32
}

func (d *DB) node(n uint32) (node, error) {
	data, err := d.page(n)
	if err != nil {
		return node{}, err
	}
	h := 0
	if n == 1 {
		h = 100
	}
	var nd node
	nd.data = data
	ptrs := h + 8
	switch data[h] {
	case 13:
		nd.leaf = true
	case 5:
		nd.right = binary.BigEndian.Uint32(data[h+8:])
		ptrs = h + 12
	default:
		return node{}, ErrCorrupt
	}
	count := int(binary.BigEndian.Uint16(data[h+3:]))
	if ptrs+2*count > d.usable {
		return node{}, ErrCorrupt
	}
	nd.cells = make([]int, count)
	for i := range count {
		c := int(binary.BigEndian.Uint16(data[ptrs+2*i:]))
		if c < ptrs+2*count || c >= d.usable {
			return node{}, ErrCorrupt
		}
		nd.cells[i] = c
	}
	return nd, nil
}

type Row struct {
	ID    int64
	alias int
	p     payload
	types []uint64
	offs  []int
	err   error
}

type payload struct {
	d     *DB
	buf   []byte
	total int
	next  uint32
	own   bool
}

func (p *payload) bytes(off, n int) ([]byte, error) {
	if off < 0 || n < 0 || off > p.total || n > p.total-off {
		return nil, ErrCorrupt
	}
	for off+n > len(p.buf) {
		if p.next == 0 {
			return nil, ErrCorrupt
		}
		pg, err := p.d.page(p.next)
		if err != nil {
			return nil, err
		}
		if !p.own {
			p.buf, p.own = append([]byte(nil), p.buf...), true
		}
		take := min(p.d.usable-4, p.total-len(p.buf))
		if take <= 0 {
			return nil, ErrCorrupt
		}
		p.buf = append(p.buf, pg[4:4+take]...)
		p.next = binary.BigEndian.Uint32(pg)
	}
	return p.buf[off : off+n], nil
}

func (d *DB) leafRow(nd node, i, alias int) (Row, error) {
	c := nd.data[nd.cells[i]:d.usable]
	size, k := varint(c)
	if k == 0 || size > maxPayload {
		return Row{}, ErrCorrupt
	}
	id, j := varint(c[k:])
	if j == 0 {
		return Row{}, ErrCorrupt
	}
	c = c[k+j:]
	total := int(size)
	local := d.local(total)
	p := payload{d: d, total: total}
	if local < total {
		if len(c) < local+4 {
			return Row{}, ErrCorrupt
		}
		p.buf, p.next = c[:local], binary.BigEndian.Uint32(c[local:])
	} else {
		if len(c) < total {
			return Row{}, ErrCorrupt
		}
		p.buf = c[:total]
	}
	r := Row{ID: int64(id), alias: alias, p: p}
	return r, r.header()
}

func (d *DB) local(total int) int {
	u := d.usable
	x := u - 35
	if total <= x {
		return total
	}
	m := (u-12)*32/255 - 23
	k := m + (total-m)%(u-4)
	if k <= x {
		return k
	}
	return m
}

func (r *Row) header() error {
	head, err := r.p.bytes(0, min(9, r.p.total))
	if err != nil {
		return err
	}
	hs, k := varint(head)
	if k == 0 || int(hs) > r.p.total || int(hs) < k {
		return ErrCorrupt
	}
	head, err = r.p.bytes(0, int(hs))
	if err != nil {
		return err
	}
	off := int(hs)
	for pos := k; pos < int(hs); {
		t, n := varint(head[pos:])
		if n == 0 {
			return ErrCorrupt
		}
		pos += n
		size := serialSize(t)
		if size < 0 || size > r.p.total-off {
			return ErrCorrupt
		}
		r.types = append(r.types, t)
		r.offs = append(r.offs, off)
		off += size
	}
	if off > r.p.total {
		return ErrCorrupt
	}
	return nil
}

func serialSize(t uint64) int {
	switch {
	case t <= 4:
		return []int{0, 1, 2, 3, 4}[t]
	case t == 5:
		return 6
	case t == 6 || t == 7:
		return 8
	case t < 12:
		return 0
	case t > 2*maxPayload+13:
		return -1
	}
	return int((t - 12) / 2)
}

func (r *Row) raw(i int) (uint64, []byte, bool) {
	if i < 0 || i >= len(r.types) {
		return 0, nil, false
	}
	t := r.types[i]
	b, err := r.p.bytes(r.offs[i], serialSize(t))
	if err != nil {
		return 0, nil, false
	}
	return t, b, true
}

func (r *Row) Int(i int) (int64, bool) {
	if i == r.alias && i >= 0 {
		return r.ID, true
	}
	t, b, ok := r.raw(i)
	if !ok {
		return 0, false
	}
	switch {
	case t == 8:
		return 0, true
	case t == 9:
		return 1, true
	case t >= 1 && t <= 6:
		var v int64
		for _, c := range b {
			v = v<<8 | int64(c)
		}
		shift := 64 - 8*len(b)
		return v << shift >> shift, true
	}
	return 0, false
}

func (r *Row) Float(i int) (float64, bool) {
	t, b, ok := r.raw(i)
	if ok && t == 7 {
		return math.Float64frombits(binary.BigEndian.Uint64(b)), true
	}
	v, ok := r.Int(i)
	return float64(v), ok
}

func (r *Row) Text(i int) (string, bool) {
	t, b, ok := r.raw(i)
	if !ok || t < 13 || t%2 == 0 {
		return "", false
	}
	return string(b), true
}

func (r *Row) Blob(i int) ([]byte, bool) {
	t, b, ok := r.raw(i)
	if !ok || t < 12 || t%2 != 0 {
		return nil, false
	}
	return b, true
}

func (r *Row) Null(i int) bool {
	if i == r.alias {
		return false
	}
	t, _, ok := r.raw(i)
	return !ok || t == 0
}

type Table struct {
	d     *DB
	root  uint32
	cols  map[string]int
	alias int
}

func (d *DB) Table(name string) (t *Table, err error) {
	defer func() {
		if recover() != nil {
			t, err = nil, ErrCorrupt
		}
	}()
	return d.table(name)
}

func (d *DB) table(name string) (*Table, error) {
	var found *Table
	err := d.walk(1, -1, false, 0, map[uint32]bool{}, func(r *Row) bool {
		kind, _ := r.Text(0)
		got, _ := r.Text(1)
		if kind != "table" || got != name {
			return true
		}
		root, ok := r.Int(3)
		sql, ok2 := r.Text(4)
		if !ok || !ok2 || root <= 0 || root > math.MaxUint32 {
			return false
		}
		cols, alias, ok := columns(sql)
		if ok {
			found = &Table{d: d, root: uint32(root), cols: cols, alias: alias}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, ErrNoTable
	}
	return found, nil
}

func (t *Table) Col(name string) int {
	if i, ok := t.cols[name]; ok {
		return i
	}
	return -1
}

func (t *Table) Rows(newestFirst bool, fn func(r *Row) bool) error {
	return guarded(func() error { return t.rows(newestFirst, fn) })
}

func (t *Table) rows(newestFirst bool, fn func(r *Row) bool) error {
	return t.d.walk(t.root, t.alias, newestFirst, 0, map[uint32]bool{}, fn)
}

func (d *DB) walk(n uint32, alias int, reverse bool, depth int, seen map[uint32]bool, fn func(r *Row) bool) error {
	_, err := d.visit(n, alias, reverse, depth, seen, fn)
	return err
}

func (d *DB) visit(n uint32, alias int, reverse bool, depth int, seen map[uint32]bool, fn func(r *Row) bool) (bool, error) {
	if depth > maxDepth || seen[n] {
		return false, ErrCorrupt
	}
	seen[n] = true
	nd, err := d.node(n)
	if err != nil {
		return false, err
	}
	count := len(nd.cells)
	at := func(i int) int {
		if reverse {
			return count - 1 - i
		}
		return i
	}
	if nd.leaf {
		for i := range count {
			r, err := d.leafRow(nd, at(i), alias)
			if err != nil {
				return false, err
			}
			if !fn(&r) {
				return false, nil
			}
		}
		return true, nil
	}
	children := make([]uint32, 0, count+1)
	for _, c := range nd.cells {
		if c+4 > d.usable {
			return false, ErrCorrupt
		}
		children = append(children, binary.BigEndian.Uint32(nd.data[c:]))
	}
	children = append(children, nd.right)
	for i := range children {
		child := children[i]
		if reverse {
			child = children[len(children)-1-i]
		}
		more, err := d.visit(child, alias, reverse, depth+1, seen, fn)
		if err != nil || !more {
			return more, err
		}
	}
	return true, nil
}

func columns(sql string) (map[string]int, int, bool) {
	open, end := strings.IndexByte(sql, '('), strings.LastIndexByte(sql, ')')
	if open < 0 || end <= open || strings.Contains(strings.ToUpper(sql[end:]), "WITHOUT ROWID") {
		return nil, -1, false
	}
	cols := map[string]int{}
	types := map[string]string{}
	var pk []string
	alias := -1
	for _, part := range splitTop(sql[open+1 : end]) {
		name, rest := firstWord(part)
		if name == "" {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(rest))
		switch strings.ToUpper(name) {
		case "CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN":
			if !isQuoted(part) {
				if i := strings.Index(strings.ToUpper(part), "PRIMARY KEY"); i >= 0 {
					if inner := parenthesised(part[i:]); inner != "" {
						for _, c := range splitTop(inner) {
							w, _ := firstWord(c)
							pk = append(pk, w)
						}
					}
				}
				continue
			}
		}
		if _, dup := cols[name]; dup {
			return nil, -1, false
		}
		cols[name] = len(cols)
		typ, _ := firstWord(rest)
		types[name] = strings.ToUpper(typ)
		if strings.Contains(upper, "PRIMARY KEY") && types[name] == "INTEGER" && !strings.Contains(upper, "PRIMARY KEY DESC") {
			alias = cols[name]
		}
	}
	if len(pk) == 1 && types[pk[0]] == "INTEGER" {
		alias = cols[pk[0]]
	}
	return cols, alias, len(cols) > 0
}

func isQuoted(part string) bool {
	s := strings.TrimSpace(part)
	return s != "" && strings.ContainsRune("`\"[", rune(s[0]))
}

func firstWord(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	closer := map[byte]byte{'`': '`', '"': '"', '[': ']'}
	if c, ok := closer[s[0]]; ok {
		if j := strings.IndexByte(s[1:], c); j >= 0 {
			return s[1 : j+1], s[j+2:]
		}
		return "", ""
	}
	j := strings.IndexAny(s, " \t\r\n(")
	if j < 0 {
		return s, ""
	}
	return s[:j], s[j:]
}

func parenthesised(s string) string {
	open := strings.IndexByte(s, '(')
	if open < 0 {
		return ""
	}
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[open+1 : i]
			}
		}
	}
	return ""
}

func splitTop(s string) []string {
	var parts []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '[':
			quote = ']'
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}
