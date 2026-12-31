# Regenerate from repo root: PATH="./bin:$HOME/go/bin:$PATH" vhs docs/demo.tape
# Requires: vhs, ttyd, Chrome/Chromium, ffmpeg
Output assets/demo.gif
Set FontSize 13
Set Width 1200
Set Height 780
Set Theme "Catppuccin Mocha"
Set Padding 18
Set TypingSpeed 42ms
Set Shell bash

Env PATH "/tmp:./bin:$HOME/go/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
Env NO_COLOR ""

Hide
Type "make build >/dev/null && cp -f bin/ciroots /tmp/ciroots && clear"
Enter
Sleep 2.5s
Show

Type "# ciroots — who uses shared GitLab CI templates"
Enter
Sleep 350ms
Type "ciroots demo"
Enter
Sleep 5.5s
Type "clear"
Enter
Sleep 250ms
Type "ciroots who-uses northwind/ci-templates:templates/go-test.yml -s examples/demo.json"
Enter
Sleep 2.8s
Type "clear"
Enter
Sleep 250ms
Type "ciroots impact --project northwind/ci-templates --files templates/go-test.yml -s examples/demo.json"
Enter
Sleep 3s
Type "clear"
Enter
Sleep 250ms
Type "ciroots audit -s examples/demo.json"
Enter
Sleep 3.5s
