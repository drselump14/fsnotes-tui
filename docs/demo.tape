# Records docs/demo.gif with vhs (https://github.com/charmbracelet/vhs).
#
#   go build -o fsn . && vhs docs/demo.tape
#
# Runs on a temporary copy of docs/demo, so the repo is not changed.

Output docs/demo.gif

Set Shell "bash"
Set FontSize 16
Set Width 1400
Set Height 760
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 120ms

Hide
Type `F="$PWD/fsn" D="$(mktemp -d)" && cp -R docs/demo/. "$D" && cd "$D"`
Enter
# Fixed modification times give a stable newest-first order.
Type `touch -t 202611300900 "Work/Weekly planning.md"; touch -t 202611290900 "Travel/Kyoto trip.md"; touch -t 202611280900 Ideas.md; touch -t 202611270900 "Work/Meeting notes.md"; touch -t 202611260900 Recipes/Pancakes.txt; touch -t 202611250900 "Work/Release checklist.md"; touch -t 202611240900 "Recipes/Tomato soup.md"`
Enter
Type `export FSNOTES_EDITOR="nvim --clean"; clear; "$F" "$D"`
Enter
Sleep 1.5s
Show

# Browse: the preview follows the selection
Sleep 1.5s
Down@700ms 3
Sleep 1s
Up@400ms 3
Sleep 800ms

# Full-text search: "release" matches titles and note bodies
Type "/"
Sleep 400ms
Type "release"
Sleep 1.5s
Enter
Sleep 600ms
Down@700ms 2
Sleep 1.5s

# Edit in Neovim, then return to the list
Enter
Sleep 1.2s
Type "Go"
Type "- Ship it on Friday"
Escape
Sleep 800ms
Type ":wq"
Enter
Sleep 1.5s

# Clear the search: the edited note is now at the top
Escape
Sleep 2s

# Folders panel
Type "f"
Sleep 800ms
Tab
Down@600ms 2
Sleep 2s
Up@400ms 2
Tab
Type "f"
Sleep 1s
Type "q"
Sleep 300ms
