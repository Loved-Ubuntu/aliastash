# aliastash

Your bash and zsh aliases in one place: view, add, edit, clone and delete them
in a terminal list, or from the command line. `als` is a short name for it:
installed next to it as a command, so it works right away, and also kept as an
alias you can rename.

- A change reaches every open shell at its next prompt: no `source ~/.bashrc`
- Folders (also inside folders), notes and search
- Warns when an alias would hide a command, refuses names a shell cannot use
- Imports the aliases your shells already have, and moves them to another
  computer with export and import
- Your startup files get one line, and nothing else in them is ever changed
- Colour themes (Settings → Theme), the same as Warp's, previewed as you pick

## Install

Download the latest build (amd64; use `aliastash-linux-arm64` on ARM):

```sh
mkdir -p ~/.local/bin
curl -fL -o ~/.local/bin/aliastash https://github.com/Loved-Ubuntu/aliastash/releases/download/latest/aliastash-linux-amd64
chmod +x ~/.local/bin/aliastash
ln -sf aliastash ~/.local/bin/als   # the short name
aliastash setup
```

Or build from source (needs `git` and Go 1.26+):

```sh
curl -fsSL https://raw.githubusercontent.com/Loved-Ubuntu/aliastash/main/install.sh | sh
```

`aliastash setup` adds one line to `~/.bashrc` and `~/.zshrc` (those that
exist). New shells then have your aliases; `aliastash setup --remove` takes the
line out again.

## Usage

```
aliastash                      open the list (or: als)
aliastash list                 print all aliases
aliastash add gs 'git status'  add an alias (--folder f, --note n, --force)
aliastash rm gs                remove an alias
aliastash import --shells      add the aliases bash and zsh have now
aliastash export <file>        save all aliases to a file
aliastash import <file>        load an export, or a file with alias lines (--replace)
aliastash completion bash|zsh  tab completion: source <(aliastash completion bash)
aliastash man [--install]      the manual (--install: so that `man aliastash` works)
aliastash update [--source]    update to the latest release (or build from source)
```

`aliastash update` (or Settings → Update aliastash, or `u`) downloads the latest
release, checks it against the release's `SHA256SUMS`, makes sure it runs, and
only then replaces itself; `als` keeps pointing at it. Settings → Update
settings can make it build from the git source instead (needs `git` and Go).

Keys in the list: `Enter` edit, `a` add, `C` clone, `e` edit, `d` delete, `n`
new folder, `Ctrl+R` search, `q` quit.

## How it works

The aliases are kept in `~/.config/aliastash/aliases.json`. On every change
aliastash writes `aliases.sh` from them. The line in your startup file reads
`init.sh`, which loads `aliases.sh` and, before each prompt, loads it again when
it changed. That check only uses shell builtins, so it costs nothing per prompt.
An alias you delete also disappears from open shells.

Importing from your shells copies your aliases; your startup files are left as
they are, so you can remove the old lines yourself when you like.

## Contributing

Pull requests are welcome. Run `make test` before sending one. Contributions
are licensed under the GPL-3.0-or-later, like the rest of the project.

## License

[GPL-3.0-or-later](LICENSE): free to use, copy and change; if you distribute a
changed version, it must stay open source under the same license.
