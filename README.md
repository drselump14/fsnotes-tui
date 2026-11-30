# fsn

A terminal UI for browsing, searching and editing [FSNotes](https://fsnot.es) notes, with editing in Neovim.

![fsn demo: browsing notes, full-text search, editing in Neovim, folders panel](docs/demo.gif)

FSNotes keeps notes as plain files, so fsn works on the storage folder directly. FSNotes picks up any change made from fsn.

## Features

- **Full-text search.** `/` filters by title and note body. Several words must all match. Title matches are listed first.
- **Markdown preview.** The selected note is rendered in the right panel with [glamour](https://github.com/charmbracelet/glamour).
- **Edit in Neovim.** `enter` opens the note in `nvim`. When you quit, the list refreshes.
- **Full-page view.** `v` opens the note in [mdd](https://github.com/qu8n/mddog), if installed.
- **Manage notes.** Create, rename and move notes to the Trash.
- **Folders panel.** Hidden by default. Press `f` to show it.
- **Note formats.** Reads `.md`, `.markdown` and `.txt` notes, and `.textbundle` notes (edits their `text.markdown`).

![Full-text search with the folders panel open](docs/search.png)

## Install

Requires Go 1.24.2 or newer.

```sh
git clone https://github.com/drselump14/fsnotes-tui.git
cd fsnotes-tui
go build -o fsn .
cp fsn ~/.local/bin/   # or anywhere on your PATH
```

Optional, for `v`:

```sh
brew install qu8n/tap/mddog
```

## Usage

```sh
fsn              # use the FSNotes storage folder
fsn ~/notes      # or any folder of Markdown notes
```

The FSNotes storage folder is found automatically. fsn checks the iCloud location first, then the local app container:

- `~/Library/Mobile Documents/iCloud~co~fluder~fsnotes/Documents`
- `~/Library/Containers/co.fluder.FSNotes/Data/Documents`

### Keys

| Key | Action |
|---|---|
| `enter` / `e` | Edit the note in Neovim |
| `v` | View the note full-screen in mdd |
| `/` | Search titles and note text (`esc` clears) |
| `n` | New note in the current folder |
| `r` | Rename the note |
| `d` | Move the note to Trash (deletes permanently if already in Trash) |
| `f` | Show or hide the folders panel |
| `tab`, `h` / `l` | Switch between the folders panel and the note list |
| `t` | Show or hide notes in Trash |
| `R` | Rescan the notes folder |
| `q` | Quit |

### Configuration

| Variable | Default | Purpose |
|---|---|---|
| `FSNOTES_DIR` | auto-detected | Notes folder |
| `FSNOTES_EDITOR` | `nvim` | Editor command, may include arguments |
| `FSNOTES_EXT` | `md` | File extension for new notes |

## How search works

All notes are read into memory at startup. With about 950 notes (0.8 MB), startup takes about 80 ms and each keystroke filters in under 1 ms. FSNotes' own cache only stores a short preview of each note, so fsn doesn't use it.

## Demo recording

`docs/demo.gif` is recorded with [vhs](https://github.com/charmbracelet/vhs) from `docs/demo.tape`, using the sample notes in `docs/demo/`:

```sh
go build -o fsn . && vhs docs/demo.tape
```
