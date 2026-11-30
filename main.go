// fsn: TUI browser for FSNotes storage. Opens notes in neovim.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

const (
	allFolders = "★ All"
	rootFolder = "/"
	trashDir   = "Trash"
)

var noteExts = map[string]bool{".md": true, ".markdown": true, ".txt": true}

// ---------- data ----------

type note struct {
	name   string // display title (file name without extension)
	path   string // file or .textbundle dir
	edit   string // file handed to the editor
	folder string // relative folder, "" for root
	mod    time.Time
	bundle bool
	search string // lowercased "title\ncontent", used by the filter
}

func (n note) Title() string { return n.name }
func (n note) Description() string {
	f := n.folder
	if f == "" {
		f = rootFolder
	}
	return n.mod.Format("2006-01-02 15:04") + " · " + f
}
func (n note) FilterValue() string { return n.search }

func searchText(title, file string) string {
	b, _ := os.ReadFile(file)
	return strings.ToLower(title + "\n" + strings.ToValidUTF8(string(b), ""))
}

// fullTextFilter matches when every space-separated term appears in the
// title or body (case-insensitive). Title matches rank first; order within
// each group is kept (newest first).
func fullTextFilter(term string, targets []string) []list.Rank {
	terms := strings.Fields(strings.ToLower(term))
	var titleHits, bodyHits []list.Rank
	for i, t := range targets {
		title, _, _ := strings.Cut(t, "\n")
		inTitle, ok := true, true
		var idx []int
		for _, q := range terms {
			if !strings.Contains(t, q) {
				ok = false
				break
			}
			if j := strings.Index(title, q); j >= 0 {
				start := utf8.RuneCountInString(title[:j])
				for k := 0; k < utf8.RuneCountInString(q); k++ {
					idx = append(idx, start+k)
				}
			} else {
				inTitle = false
			}
		}
		if !ok {
			continue
		}
		if inTitle {
			titleHits = append(titleHits, list.Rank{Index: i, MatchedIndexes: idx})
		} else {
			bodyHits = append(bodyHits, list.Rank{Index: i, MatchedIndexes: idx})
		}
	}
	return append(titleHits, bodyHits...)
}

type folderItem string

func (f folderItem) Title() string       { return string(f) }
func (f folderItem) Description() string { return "" }
func (f folderItem) FilterValue() string { return string(f) }

func defaultRoot() string {
	if d := os.Getenv("FSNOTES_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	for _, c := range []string{
		filepath.Join(home, "Library/Mobile Documents/iCloud~co~fluder~fsnotes/Documents"),
		filepath.Join(home, "Library/Containers/co.fluder.FSNotes/Data/Documents"),
	} {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return "."
}

func scan(root string, withTrash bool) ([]note, error) {
	var notes []note
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		name := d.Name()
		if p != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if !withTrash && rel == trashDir {
				return filepath.SkipDir
			}
			if strings.HasSuffix(name, ".textbundle") {
				edit := filepath.Join(p, "text.markdown")
				if st, err := os.Stat(edit); err == nil {
					title := strings.TrimSuffix(name, ".textbundle")
					notes = append(notes, note{
						name:   title,
						path:   p,
						edit:   edit,
						folder: relFolder(root, filepath.Dir(p)),
						mod:    st.ModTime(),
						bundle: true,
						search: searchText(title, edit),
					})
				}
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !noteExts[ext] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		title := strings.TrimSuffix(name, filepath.Ext(name))
		notes = append(notes, note{
			name:   title,
			path:   p,
			edit:   p,
			folder: relFolder(root, filepath.Dir(p)),
			mod:    info.ModTime(),
			search: searchText(title, p),
		})
		return nil
	})
	sort.Slice(notes, func(i, j int) bool { return notes[i].mod.After(notes[j].mod) })
	return notes, err
}

func relFolder(root, dir string) string {
	r, err := filepath.Rel(root, dir)
	if err != nil || r == "." {
		return ""
	}
	return r
}

func sanitize(name string) string {
	name = strings.TrimSpace(name)
	return strings.NewReplacer("/", "-", ":", "-").Replace(name)
}

// ---------- model ----------

type mode int

const (
	modeBrowse mode = iota
	modeNew
	modeRename
	modeConfirmDelete
)

type editorDoneMsg struct {
	path string
	err  error
}

type model struct {
	root        string
	editor      []string
	ext         string
	all         []note
	folders     list.Model
	notes       list.Model
	input       textinput.Model
	mode        mode
	focus       int // 0 folders, 1 notes
	showTrash   bool
	showFolders bool
	status      string
	w, h        int
	prevPath    string
	prevText    string
	pendingSel  string // note to select once the list finishes re-filtering
	md          *glamour.TermRenderer
	mdWidth     int
}

// mdStyle is picked before the TUI starts; glamour's auto style would query
// the terminal while Bubble Tea owns it.
var mdStyle = "dark"

func newModel(root string) model {
	fd := list.NewDefaultDelegate()
	fd.ShowDescription = false
	fd.SetSpacing(0)
	folders := list.New(nil, fd, 0, 0)
	folders.Title = "Folders"
	folders.SetShowHelp(false)
	folders.SetShowStatusBar(false)

	notes := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	notes.Title = "Notes"
	notes.SetShowHelp(false)
	notes.Filter = fullTextFilter

	ti := textinput.New()
	ti.CharLimit = 200

	ed := strings.Fields(os.Getenv("FSNOTES_EDITOR"))
	if len(ed) == 0 {
		ed = []string{"nvim"}
	}
	ext := os.Getenv("FSNOTES_EXT")
	if ext == "" {
		ext = "md"
	}
	m := model{root: root, editor: ed, ext: strings.TrimPrefix(ext, "."), folders: folders, notes: notes, input: ti, focus: 1}
	m.rescan("")
	return m
}

func (m *model) rescan(selectPath string) tea.Cmd {
	all, err := scan(m.root, m.showTrash)
	if err != nil {
		m.status = "scan error: " + err.Error()
	}
	m.all = all

	cur := m.currentFolder()
	set := map[string]bool{}
	for _, n := range all {
		f := n.folder
		if f == "" {
			f = rootFolder
		}
		set[f] = true
	}
	names := make([]string, 0, len(set))
	for f := range set {
		names = append(names, f)
	}
	sort.Strings(names)
	items := []list.Item{folderItem(allFolders)}
	sel := 0
	for i, f := range names {
		items = append(items, folderItem(f))
		if f == cur {
			sel = i + 1
		}
	}
	cmd1 := m.folders.SetItems(items)
	m.folders.Select(sel)
	cmd2 := m.applyFilter(selectPath)
	m.prevPath = "" // force preview reload
	return tea.Batch(cmd1, cmd2)
}

func (m model) currentFolder() string {
	if it, ok := m.folders.SelectedItem().(folderItem); ok {
		return string(it)
	}
	return allFolders
}

func (m model) currentNote() (note, bool) {
	n, ok := m.notes.SelectedItem().(note)
	return n, ok
}

func (m *model) applyFilter(selectPath string) tea.Cmd {
	if selectPath == "" {
		if n, ok := m.currentNote(); ok {
			selectPath = n.path
		}
	}
	folder := m.currentFolder()
	var items []list.Item
	for _, n := range m.all {
		switch folder {
		case allFolders:
		case rootFolder:
			if n.folder != "" {
				continue
			}
		default:
			if n.folder != folder && !strings.HasPrefix(n.folder, folder+string(os.PathSeparator)) {
				continue
			}
		}
		items = append(items, n)
	}
	cmd := m.notes.SetItems(items)
	if selectPath != "" {
		if m.notes.FilterState() == list.Unfiltered {
			m.selectVisible(selectPath)
		} else {
			// filtered results arrive later via FilterMatchesMsg
			m.pendingSel = selectPath
		}
	}
	return cmd
}

// selectVisible moves the cursor to the note at path. Select takes an index
// into the visible (possibly filtered) items.
func (m *model) selectVisible(path string) {
	for i, it := range m.notes.VisibleItems() {
		if it.(note).path == path {
			m.notes.Select(i)
			return
		}
	}
}

func (m *model) refreshPreview() {
	n, ok := m.currentNote()
	if !ok {
		m.prevPath, m.prevText = "", ""
		return
	}
	if n.path == m.prevPath {
		return
	}
	m.prevPath = n.path
	f, err := os.Open(n.edit)
	if err != nil {
		m.prevText = "(cannot read: " + err.Error() + ")"
		return
	}
	defer f.Close()
	buf := make([]byte, 16384) // cap preview input; huge notes stay fast
	k, _ := f.Read(buf)
	src := strings.ReplaceAll(strings.ToValidUTF8(string(buf[:k]), ""), "\t", "    ")

	pw := m.previewWidth()
	if m.md == nil || m.mdWidth != pw {
		wrap := pw - 4
		if wrap < 10 {
			wrap = 10
		}
		r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(mdStyle), glamour.WithWordWrap(wrap))
		if err == nil {
			m.md, m.mdWidth = r, pw
		}
	}
	if m.md != nil {
		if out, err := m.md.Render(src); err == nil {
			m.prevText = strings.Trim(out, "\n")
			return
		}
	}
	m.prevText = src
}

func (m model) previewWidth() int {
	used := m.notes.Width() + 2
	if m.showFolders {
		used += m.folders.Width() + 2
	}
	pw := m.w - used - 2
	if pw < 1 {
		pw = 1
	}
	return pw
}

func (m model) openEditor(n note) tea.Cmd {
	args := append(append([]string{}, m.editor[1:]...), n.edit)
	c := exec.Command(m.editor[0], args...)
	c.Dir = filepath.Dir(n.edit)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: n.path, err: err} })
}

// openViewer shows the note full-screen in mdd (mddog); quitting returns here.
func (m model) openViewer(n note) tea.Cmd {
	if _, err := exec.LookPath("mdd"); err != nil {
		return func() tea.Msg {
			return editorDoneMsg{path: n.path, err: errors.New("mdd not found: brew install qu8n/tap/mddog")}
		}
	}
	c := exec.Command("mdd", n.edit)
	c.Dir = filepath.Dir(n.edit)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: n.path, err: err} })
}

func (m *model) targetDir() string {
	f := m.currentFolder()
	if f == allFolders || f == rootFolder || f == trashDir || strings.HasPrefix(f, trashDir+"/") {
		return m.root
	}
	return filepath.Join(m.root, f)
}

func (m *model) startInput(md mode, prompt, value string) tea.Cmd {
	m.mode = md
	m.input.Prompt = prompt
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *model) sizes() {
	ih := m.h - 3 // border + status line
	if ih < 3 {
		ih = 3
	}
	fw := 22
	rest := m.w - (fw + 2)
	if !m.showFolders {
		rest = m.w
	}
	nw := min(max(rest*30/100-2, 24), 60)
	m.folders.SetSize(fw, ih)
	m.notes.SetSize(nw, ih)
}

// ---------- tea ----------

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.sizes()
		m.prevPath = "" // re-render preview at new width
	case editorDoneMsg:
		if msg.err != nil {
			m.status = "editor: " + msg.err.Error()
		} else {
			m.status = ""
		}
		cmds = append(cmds, m.rescan(msg.path))
	case tea.KeyMsg:
		if m.mode != modeBrowse {
			cmd := m.updateInput(msg)
			m.refreshPreview()
			return m, cmd
		}
		filtering := m.notes.FilterState() == list.Filtering || m.folders.FilterState() == list.Filtering
		if !filtering {
			if cmd, handled := m.handleKey(msg); handled {
				m.refreshPreview()
				return m, cmd
			}
		}
		if m.focus == 0 {
			before := m.currentFolder()
			var cmd tea.Cmd
			m.folders, cmd = m.folders.Update(msg)
			cmds = append(cmds, cmd)
			if m.currentFolder() != before {
				cmds = append(cmds, m.applyFilter(""))
			}
		} else {
			cur, _ := m.currentNote()
			wasFiltered := m.notes.FilterState() != list.Unfiltered
			var cmd tea.Cmd
			m.notes, cmd = m.notes.Update(msg)
			cmds = append(cmds, cmd)
			if wasFiltered && m.notes.FilterState() == list.Unfiltered && cur.path != "" {
				m.selectVisible(cur.path) // keep the same note when the search is cleared
			}
		}
		m.refreshPreview()
		return m, tea.Batch(cmds...)
	}
	var cmd tea.Cmd
	m.notes, cmd = m.notes.Update(msg)
	cmds = append(cmds, cmd)
	if _, ok := msg.(list.FilterMatchesMsg); ok && m.pendingSel != "" {
		// the list re-filtered after SetItems; now the note can be selected
		m.selectVisible(m.pendingSel)
		m.pendingSel = ""
	}
	m.refreshPreview()
	return m, tea.Batch(cmds...)
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "ctrl+c", "q":
		return tea.Quit, true
	case "f":
		m.showFolders = !m.showFolders
		if !m.showFolders {
			m.focus = 1
		}
		m.sizes()
		m.prevPath = ""
		return nil, true
	case "tab", "shift+tab":
		if m.showFolders {
			m.focus = 1 - m.focus
		}
		return nil, true
	case "h", "left":
		if m.showFolders {
			m.focus = 0
		}
		return nil, true
	case "l", "right":
		m.focus = 1
		return nil, true
	case "enter", "e":
		if m.focus == 0 {
			m.focus = 1
			return nil, true
		}
		if n, ok := m.currentNote(); ok {
			return m.openEditor(n), true
		}
		return nil, true
	case "n":
		return m.startInput(modeNew, "New note title: ", ""), true
	case "r":
		if n, ok := m.currentNote(); ok {
			return m.startInput(modeRename, "Rename: ", n.name), true
		}
		return nil, true
	case "d":
		if n, ok := m.currentNote(); ok {
			m.mode = modeConfirmDelete
			if strings.HasPrefix(n.folder, trashDir) {
				m.status = fmt.Sprintf("PERMANENTLY delete %q? (y/n)", n.name)
			} else {
				m.status = fmt.Sprintf("Move %q to Trash? (y/n)", n.name)
			}
		}
		return nil, true
	case "esc":
		if m.notes.FilterState() == list.FilterApplied || m.folders.FilterState() == list.FilterApplied {
			return nil, false // let list clear its filter
		}
		return nil, true
	case "v":
		if n, ok := m.currentNote(); ok {
			return m.openViewer(n), true
		}
		return nil, true
	case "R", "ctrl+r":
		m.status = "rescanned"
		return m.rescan(""), true
	case "t":
		m.showTrash = !m.showTrash
		return m.rescan(""), true
	}
	return nil, false
}

func (m *model) updateInput(msg tea.KeyMsg) tea.Cmd {
	if m.mode == modeConfirmDelete {
		m.mode = modeBrowse
		if msg.String() != "y" {
			m.status = "cancelled"
			return nil
		}
		n, ok := m.currentNote()
		if !ok {
			return nil
		}
		if err := m.deleteNote(n); err != nil {
			m.status = "delete: " + err.Error()
		} else {
			m.status = "deleted " + n.name
		}
		return m.rescan("")
	}

	switch msg.String() {
	case "esc", "ctrl+c":
		m.mode = modeBrowse
		m.input.Blur()
		return nil
	case "enter":
		val := m.input.Value()
		md := m.mode
		m.mode = modeBrowse
		m.input.Blur()
		switch md {
		case modeNew:
			name := sanitize(val)
			if name == "" {
				return nil
			}
			p := filepath.Join(m.targetDir(), name+"."+m.ext)
			f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
			if err != nil {
				m.status = "create: " + err.Error()
				return nil
			}
			fmt.Fprintf(f, "# %s\n\n", name)
			f.Close()
			cmd := m.rescan(p)
			n := note{name: name, path: p, edit: p}
			return tea.Batch(cmd, m.openEditor(n))
		case modeRename:
			n, ok := m.currentNote()
			name := sanitize(val)
			if !ok || name == "" || name == n.name {
				return nil
			}
			var dst string
			if n.bundle {
				dst = filepath.Join(filepath.Dir(n.path), name+".textbundle")
			} else {
				dst = filepath.Join(filepath.Dir(n.path), name+filepath.Ext(n.path))
			}
			if _, err := os.Stat(dst); err == nil {
				m.status = "rename: target exists"
				return nil
			}
			if err := os.Rename(n.path, dst); err != nil {
				m.status = "rename: " + err.Error()
				return nil
			}
			m.status = "renamed"
			return m.rescan(dst)
		}
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

func (m *model) deleteNote(n note) error {
	if strings.HasPrefix(n.folder, trashDir) {
		return os.RemoveAll(n.path)
	}
	td := filepath.Join(m.root, trashDir)
	if err := os.MkdirAll(td, 0o755); err != nil {
		return err
	}
	base := filepath.Base(n.path)
	dst := filepath.Join(td, base)
	if _, err := os.Stat(dst); err == nil {
		ext := filepath.Ext(base)
		dst = filepath.Join(td, strings.TrimSuffix(base, ext)+" "+time.Now().Format("20060102-150405")+ext)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(n.path, dst)
}

var (
	activeBorder   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("212"))
	inactiveBorder = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240"))
	statusStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	previewStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
)

func (m model) View() string {
	if m.w == 0 {
		return "loading…"
	}
	ih := m.h - 3
	if ih < 3 {
		ih = 3
	}
	fb, nb := inactiveBorder, inactiveBorder
	if m.focus == 0 {
		fb = activeBorder
	} else {
		nb = activeBorder
	}
	left := ""
	if m.showFolders {
		left = fb.Render(lipgloss.NewStyle().Width(m.folders.Width()).Height(ih).MaxHeight(ih).Render(m.folders.View()))
	}
	mid := nb.Render(lipgloss.NewStyle().Width(m.notes.Width()).Height(ih).MaxHeight(ih).Render(m.notes.View()))
	pw := m.previewWidth()
	right := inactiveBorder.Render(previewStyle.Width(pw).MaxWidth(pw).Height(ih).MaxHeight(ih).Render(m.prevText))
	body := lipgloss.JoinHorizontal(lipgloss.Top, mid, right)
	if m.showFolders {
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, mid, right)
	}

	var bottom string
	switch m.mode {
	case modeNew, modeRename:
		bottom = m.input.View()
	default:
		bottom = m.status
		if bottom == "" {
			trash := "off"
			if m.showTrash {
				trash = "on"
			}
			bottom = fmt.Sprintf("enter edit · v view · n new · r rename · d delete · / search · f folders · tab pane · t trash(%s) · R rescan · q quit", trash)
		}
		bottom = statusStyle.Render(bottom)
	}
	return lipgloss.JoinVertical(lipgloss.Left, body, bottom)
}

func main() {
	root := defaultRoot()
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		fmt.Fprintln(os.Stderr, "fsn: not a directory:", root)
		os.Exit(1)
	}
	if !lipgloss.HasDarkBackground() {
		mdStyle = "light"
	}
	p := tea.NewProgram(newModel(root), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
