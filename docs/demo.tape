# Regenerate from repo root (ttyd must resolve without $HOME expansion in Env):
#   cp -f "$(command -v ttyd)" /tmp/ttyd && PATH="/tmp:./bin:$PATH" vhs docs/demo.tape
# Requires: vhs, ttyd, Chrome/Chromium, ffmpeg
# First visible frame is a who-uses result (setup is Hidden) — also assets/demo.png / OG poster.
Output assets/demo.gif
Set FontSize 23
Set Width 1280
Set Height 800
Set Theme "Catppuccin Mocha"
Set Padding 16
Set TypingSpeed 38ms
Set Shell bash

Env PATH "/tmp:./bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
Env NO_COLOR ""
Env COLUMNS "100"
Env LINES "28"

Hide
Type "make build >/dev/null && cp -f bin/ciroots /tmp/ciroots && clear"
Enter
Sleep 2s
Type "ciroots who-uses northwind/ci-templates:templates/go-test.yml -s examples/demo.json"
Enter
Sleep 2.2s
Show
# Opening hold — readable who-uses table is the poster / first frame
Sleep 4s

Type "clear"
Enter
Sleep 400ms
Type "ciroots impact --project northwind/ci-templates --files templates/go-test.yml -s examples/demo.json"
Enter
Sleep 2.4s
# Hold impact summary (moving vs pinned)
Sleep 4.5s

Type "clear"
Enter
Sleep 400ms
Type "ciroots audit -s examples/demo.json --wide"
Enter
Sleep 2.6s
# Hold audit table
Sleep 4.5s
