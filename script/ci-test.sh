#!/usr/bin/env bash
# Split CI's test run so one slow package cannot hold up every other
# package's feedback, and so its own long tail runs on parallel runners.
#
# Usage:
#   script/ci-test.sh packages
#   script/ci-test.sh shard <package> <shard-index> <shard-count>
set -euo pipefail

readonly serow_pkg='github.com/antgroup/hugescm/internal/serow'

run_packages() {
	local package_list selected=()
	package_list=$(go list \
		./cmd/serow/ \
		./internal/... \
		./pkg/zeta/... \
		./modules/patchview/ \
		./modules/strengthen/ \
		./modules/vt/...)
	while IFS= read -r pkg; do
		if [[ -n $pkg && $pkg != "$serow_pkg" ]]; then
			selected+=("$pkg")
		fi
	done <<<"$package_list"
	if ((${#selected[@]} == 0)); then
		echo 'no packages selected' >&2
		exit 1
	fi
	go test -timeout=30m "${selected[@]}"
}

run_shard() {
	if (($# != 3)); then
		echo 'usage: script/ci-test.sh shard <package> <shard-index> <shard-count>' >&2
		exit 2
	fi
	local pkg=$1 index=$2 count=$3
	if ! [[ $index =~ ^[0-9]+$ && $count =~ ^[0-9]+$ ]] ||
		((count == 0 || index >= count)); then
		echo "invalid shard $index/$count" >&2
		exit 2
	fi

	local listed name sum
	listed=$(go test "$pkg" -list '^Test')
	local names=()
	# Hash each top-level name so adding a test only moves that test
	# between shards, rather than shifting every later assignment.
	while IFS= read -r name; do
		[[ $name == Test* ]] || continue
		read -r sum _ < <(printf '%s' "$name" | cksum)
		if ((sum % count == index)); then
			names+=("$name")
		fi
	done <<<"$listed"
	if ((${#names[@]} == 0)); then
		echo "no tests selected for $pkg shard $index/$count" >&2
		exit 1
	fi

	local pattern
	printf -v pattern '%s|' "${names[@]}"
	pattern="^(${pattern%|})$"
	echo "running ${#names[@]} tests from $pkg (shard $((index + 1))/$count)"
	go test -timeout=30m -count=1 -run "$pattern" "$pkg"
}

case "${1:-}" in
packages) run_packages ;;
shard)
	shift
	run_shard "$@"
	;;
*)
	echo 'usage: script/ci-test.sh packages | shard <package> <shard-index> <shard-count>' >&2
	exit 2
	;;
esac
