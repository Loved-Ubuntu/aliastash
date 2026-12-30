// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Loved-Ubuntu and aliastash contributors

package main

import (
	"fmt"
	"strings"

	"github.com/Loved-Ubuntu/aliastash/internal/store"
)

// commands are the subcommands offered after "aliastash ".
var commands = []string{"list", "add", "rm", "setup", "import", "export", "update", "completion", "man", "version", "help"}

// complete returns what may come next; words is the whole command line so far,
// ending with the word being typed. Empty lets the shell complete file names.
func complete(st *store.Store, words []string) []string {
	if len(words) < 2 {
		return nil
	}
	cur, prev := words[len(words)-1], words[1:len(words)-1]
	var all []string
	switch {
	case len(prev) == 0:
		all = commands
	case prev[0] == "rm" || prev[0] == "remove":
		for _, a := range st.Aliases {
			all = append(all, a.Name)
		}
	case prev[0] == "add" && strings.HasPrefix(cur, "-"):
		all = []string{"--folder", "--note", "--force"}
	case prev[0] == "add" && len(prev) > 1 && prev[len(prev)-1] == "--folder":
		all = st.FolderNames()
	case prev[0] == "setup":
		all = []string{"--remove"}
	case prev[0] == "import" && strings.HasPrefix(cur, "-"):
		all = []string{"--shells", "--replace"}
	case prev[0] == "completion" && len(prev) == 1:
		all = []string{"bash", "zsh"}
	case prev[0] == "man":
		all = []string{"--install"}
	case prev[0] == "update":
		all = []string{"--source", "--release"}
	}
	var out []string
	for _, c := range all {
		if strings.HasPrefix(c, cur) {
			out = append(out, c)
		}
	}
	return out
}

// The scripts complete both aliastash and its alias als.
const bashCompletion = `# aliastash completion for bash: source <(aliastash completion bash)
_aliastash() {
    local IFS=$'\n' i
    COMPREPLY=($(command aliastash __complete aliastash "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null))
    for i in "${!COMPREPLY[@]}"; do COMPREPLY[$i]=$(printf '%q' "${COMPREPLY[$i]}"); done
}
complete -o default -F _aliastash aliastash als
`

const zshCompletion = `#compdef aliastash als
# aliastash completion for zsh: source <(aliastash completion zsh)   (after compinit)
_aliastash() {
    local -a items
    items=("${(@f)$(command aliastash __complete aliastash "${(@)words[2,CURRENT]}" 2>/dev/null)}")
    if (( ${#items} )) && [[ -n ${items[1]} ]]; then compadd -a items; else _files; fi
}
compdef _aliastash aliastash als
`

func completionScript(shell string) (string, error) {
	switch shell {
	case "bash":
		return bashCompletion, nil
	case "zsh":
		return zshCompletion, nil
	}
	return "", fmt.Errorf("no completion for %q: use bash or zsh", shell)
}
