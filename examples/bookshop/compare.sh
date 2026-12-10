#!/usr/bin/env bash
# compare.sh: approximate token cost of answering 7 questions about this
# module with grep + file reads versus one gograph tool call. Tokens are
# bytes/4. Run from this directory with a built binary:
#
#   go build -o /tmp/gograph ../../cmd/gograph && GOGRAPH=/tmp/gograph bash compare.sh
#
# The grep steps are what an agent typically runs to find *and confirm* the
# answer; see README.md for how to read the result.
set -euo pipefail
GOGRAPH=${GOGRAPH:-gograph}
IDX=$(mktemp -d)
trap 'rm -rf "$IDX"' EXIT

tok() { echo $(( ($1 + 3) / 4 )); }

# grep side: each step is "g <grep -E args>" (search .go files) or "r <file>" (read it).
run_grep() {
	local total=0 calls=0 step kind arg out
	for step in "$@"; do
		kind=${step%% *}; arg=${step#* }
		if [ "$kind" = g ]; then
			out=$(eval grep -rnE --include='*.go' "$arg" . 2>/dev/null || true)
		else
			out=$(cat "$arg")
		fi
		total=$((total + ${#out})); calls=$((calls + 1))
	done
	echo "$calls $(tok $total)"
}

run_gg() { local out; out=$("$GOGRAPH" call -C . --index-dir "$IDX" "$1" "$2"); tok ${#out}; }

row() {
	local name=$1 tool=$2 args=$3 c t g; shift 3
	read -r c t <<<"$(run_grep "$@")"
	g=$(run_gg "$tool" "$args")
	printf "%-46s %6s %8s %8s\n" "$name" "$c" "$t" "$g"
}

printf "%-46s %6s %8s %8s\n" "question" "calls" "grep" "gograph"
row "who implements store.Repository" implements '{"name":"store.Repository"}' \
	"g 'Repository'" "g 'func \([a-z]+ \*?[A-Za-z]+\) (Get|Save|List)\(ctx'" \
	"r store/store.go" "r store/cached/cached.go" "r store/memory/memory.go" "r orders/orders_test.go"
row "call chain up to PlaceOrder (depth 3)" trace '{"name":"PlaceOrder","depth":3}' \
	"g 'PlaceOrder'" "g 'handlePlaceOrder'" "g 'NewServer'" "r httpapi/server.go"
row "what breaks if Repository.Save changes" impact '{"names":["store.Repository.Save"]}' \
	"g '\.Save\(|func \(.*\) Save\('" "r orders/orders.go" "r store/cached/cached.go" \
	"r store/memory/memory.go" "r orders/orders_test.go" "g 'PlaceOrder'"
row "who implements http.Handler" implements '{"name":"net/http.Handler"}' \
	"g 'ServeHTTP'" "r httpapi/server.go"
row "API of package orders" package '{"path":"orders"}' \
	"r orders/orders.go" "r orders/notify.go"
row "where is ErrNotFound used" refs '{"name":"catalog.ErrNotFound"}' \
	"g 'ErrNotFound'"
row "PlaceOrder signature, doc, callers count" symbol '{"name":"PlaceOrder"}' \
	"g 'func \(s \*Service\) PlaceOrder'" "r orders/orders.go"
