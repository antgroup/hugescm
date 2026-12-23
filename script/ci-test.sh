#!/usr/bin/env bash
# Run every CI test package except the singular slow serow package.
# That package has its own job so it does not hold up the rest.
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

run_packages
