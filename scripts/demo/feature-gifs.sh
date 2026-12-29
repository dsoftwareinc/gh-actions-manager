#!/usr/bin/env bash
# Records the features the README shows, a GIF each in docs/ (runs.gif is the one at its top), on the sample
# repositories of the make-believe GitHub API in api/: nothing real is read, started or approved.
#
#	scripts/demo/feature-gifs.sh [NAME...]   # default: all of them, see the record_ functions
source "$(dirname "$0")/lib.sh"
rows=26

server=
stop_server() {
	[ -z "$server" ] || kill "$server" 2>/dev/null || true
	server=
}
trap 'stop_server; clean_up' EXIT

open() { # open DIR COMMAND: starts COMMAND in DIR on a new copy of the sample data
	stop_server
	: >"$work/address"
	"$work/api" >"$work/address" &
	server=$!
	until [ -s "$work/address" ]; do sleep 0.1; done
	# A NO_PROXY that lists localhost would send github.localhost past the proxy.
	start "$1" "$2" "HTTP_PROXY=http://$(cat "$work/address")" NO_PROXY= no_proxy= GH_HOST=github.localhost \
		PATH="$work:$PATH" GH_TOKEN=demo GH_CONFIG_DIR="$work/config"
}
open_shop() { # the runs view of acme/shop
	rm -rf "$work/empty"
	mkdir "$work/empty"
	open "$work/empty" "$work/gh-actions-manager --repo acme/shop $*"
	wait_for 'Deploy 2.4.0'
	settle 1
}
press() { # press DELAY KEY...: presses each key, and captures what it shows
	local delay=$1 k
	shift
	for k in "$@"; do
		key "$k"
		settle 0.5
		cap "$delay"
	done
}

record_runs() { # the README's first animation: from a red run to its error
	open_shop
	cap 200
	press 70 Down
	press 320 Down
	press 60 3
	press 160 z
	press 60 /
	type_text FAIL
	key Enter
	sleep 0.3; cap 150
	press 110 n
	press 200 z
}

open_clones() { # the runs view in a folder of clones
	local r
	for r in api docs mobile shop; do
		git init -q "$work/clones/$r"
		git -C "$work/clones/$r" remote add origin "https://github.localhost/acme/$r.git" 2>/dev/null || true
	done
	open "$work/clones" "$work/gh-actions-manager"
	wait_for 'Limit the requests'
	settle 1
}

record_all_repos() {
	open_clones
	cap 130
	press 90 r
	press 100 Up
	press 260 Enter
	press 60 Down
	press 130 Down
	press 280 Enter
}

record_repos() {
	open_clones
	cap 150
	press 120 r
	press 60 Down Down
	press 100 Down
	press 200 Enter
	press 100 r
	press 90 /
	type_text mob
	cap 120
	press 220 Enter
}

record_filter() {
	open_shop
	cap 130
	press 90 /
	press 60 Right
	press 40 Down
	type_text gi
	sleep 0.3; cap 60
	press 60 Tab
	press 40 Up Up
	press 90 Right
	press 260 Enter
}

record_failures() {
	open_shop
	press 70 Down
	press 110 Down
	press 260 F
	press 60 Down Down
	press 110 Down
	press 300 Enter
	press 200 F
}

record_workflow_file() {
	open_shop
	press 70 Down Down
	press 60 2
	cap 60
	press 200 v
	press 120 Down
	press 120 Up
	press 200 v
}

record_artifacts() {
	open_shop
	cap 90
	press 110 Down
	press 90 4
	key Enter
	local i
	for i in $(seq 12); do
		sleep 0.3
		cap 25
		screen | grep -q 'Downloaded' && break
	done
	wait_for 'Downloaded'
	cap 260
}

record_dispatch() {
	open_shop
	cap 90
	key d
	wait_for 'environment\*'
	cap 130
	press 40 Down Down
	press 70 Right
	press 40 Down
	type_text 2.5.0
	press 40 Down Down
	press 90 Space
	key Enter
	wait_for 'Started Deploy'
	settle 1
	cap 280
}

record_approve() {
	open_shop
	cap 170
	press 130 a
	type_text 'Ship it'
	cap 60
	key Enter
	wait_for 'Approved'
	settle 1
	cap 280
}

record_rerun() {
	open_shop
	cap 90
	press 60 Down
	press 160 Down
	press 200 C-r
	key Enter
	wait_for 'Re-running the failed jobs'
	settle 1
	cap 260
	key x
	wait_for 'Cancel CI #417'
	cap 200
	press 150 Escape
}

record_update_actions() {
	local repo=$work/project
	mkdir -p "$repo/.github/workflows"
	git init -q "$repo"
	cat >"$repo/.github/workflows/ci.yml" <<'EOF'
name: CI
on: [push]
jobs:
  lint:
    uses: acme/workflows/.github/workflows/lint.yml@v2
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@93cb6efe18208431cddfb8368fd83d5badbf9bfd # v5.0.1
      - uses: actions/setup-go@v6
      - run: make test
EOF
	git -C "$repo" add .
	git -C "$repo" -c user.name=demo -c user.email=demo@example.com commit -qm 'Add CI'
	mkdir -p "$work/config/bin"
	# The prompt shows gh actions-manager, as installed, whether or not it is.
	printf '#!/bin/sh\nshift\nexec "%s" "$@"\n' "$work/gh-actions-manager" >"$work/config/bin/gh"
	chmod +x "$work/config/bin/gh"
	printf 'PATH="%s:$PATH"\nPS1="\\[\\e[36m\\]\\$\\[\\e[0m\\] "\n' "$work/config/bin" >"$work/bashrc"
	open "$repo" "bash --rcfile $work/bashrc"
	wait_for '\$'
	cap 60
	type_text 'gh actions-manager update-actions --update'
	key Enter
	wait_for 'Updated workflow'
	cap 260
	type_text 'git diff -U0'
	key Enter
	wait_for 'v7.0.1'
	sleep 0.3
	cap 400
}

record_neovim() { # needs nvim, the plugin's submodule, and snacks.nvim (SNACKS_DIR)
	local repo=$work/shop snacks=${SNACKS_DIR:-$HOME/.local/share/nvim/lazy/snacks.nvim}
	local plugin=$root/gh-actions-manager.nvim
	command -v nvim >/dev/null || fail "nvim not found"
	[ -d "$snacks" ] || fail "no snacks.nvim in $snacks: set SNACKS_DIR"
	[ -f "$plugin/lazy.lua" ] || fail "no plugin: run git submodule update --init"
	mkdir -p "$repo/checkout"
	git init -q "$repo"
	git -C "$repo" remote add origin https://github.localhost/acme/shop.git
	cat >"$repo/checkout/discount.go" <<'EOF'
package checkout

// Total returns the price of the items after the discount, a percentage.
func Total(items []Item, discount int) float64 {
	total := 0.0
	for _, item := range items {
		total += item.Price
	}
	return total * float64(100-discount) / 100
}
EOF
	cat >"$work/init.lua" <<EOF
vim.opt.rtp:prepend("$snacks")
vim.opt.rtp:prepend("$plugin")
vim.g.mapleader = " "
vim.o.termguicolors = true
vim.o.number = true
vim.o.showcmd = false
require("gh-actions-manager").setup({ cmd = { "$work/gh-actions-manager" }, win = { border = "rounded" } })
for _, key in ipairs(dofile("$plugin/lazy.lua")[2].keys) do
  vim.keymap.set("n", key[1], key[2])
end
EOF
	open "$repo" "nvim --clean -u $work/init.lua checkout/discount.go"
	wait_for 'func Total'
	settle 0.5
	cap 150
	key Space g a
	wait_for 'Deploy 2.4.0'
	settle 1
	cap 150
	press 70 Down
	press 300 Down
	key Escape
	sleep 0.12 # any closer than 50 ms, and Neovim takes them for alt+esc
	key Escape
	sleep 0.3
	press 200 q
	key Space g a
	settle 0.5
	wait_for 'Jobs · CI #417' # the same view, as it was left
	cap 250
}

(cd "$here" && go build -o "$work/api" ./api)
mkdir -p "$work/config" "$work/clones"
export GIT_PAGER=cat
all=(runs repos all_repos filter failures workflow_file artifacts dispatch approve rerun update_actions neovim)
[ $# -gt 0 ] || set -- "${all[@]}"
for name in "$@"; do
	name=${name//-/_}
	declare -F "record_$name" >/dev/null || fail "no recording named $name, only: ${all[*]}"
	case $name in
	runs | neovim) rows=34 ;;
	update_actions) rows=22 ;;
	*) rows=26 ;;
	esac
	"record_$name"
	finish "$root/docs/${name//_/-}.gif"
done
