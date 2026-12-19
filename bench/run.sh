#!/usr/bin/env bash
# @file run.sh
# @brief Builds sink-php, runs sink-php, Psalm and Semgrep CE on DVWA and scores them against bench/dvwa-truth.csv.
# @author Santiago Caicedo
#
# Usage: bench/run.sh
#
# Environment:
#   BENCH_WORK   work directory (default: bench/.work). Holds DVWA, tools and results.
#   BENCH_RUNS   timed runs per tool (default: 3). The median is reported.
#   SEMGREP      semgrep executable (default: semgrep on PATH).
#   SEMGREP_ANY_VERSION=1  accept a Semgrep version other than the pinned one.

set -euo pipefail

BENCH_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "${BENCH_DIR}/.." && pwd)"
WORK="${BENCH_WORK:-${BENCH_DIR}/.work}"
RUNS="${BENCH_RUNS:-3}"
SEMGREP="${SEMGREP:-semgrep}"

DVWA_URL="https://github.com/digininja/DVWA.git"
DVWA_COMMIT="5c41a21910ff71d9aabfa356193c2fb9af035661"
SEMGREP_VERSION="1.190.0"
SEMGREP_PACKS=(php phpcs-security-audit)
# composer:2.11.4 runs PHP 8.5.14. Psalm itself is pinned in bench/psalm/composer.lock.
PSALM_IMAGE="composer:2.11.4@sha256:d301f89c4b4af25be5c735b80cac42e3caaa06c638006b10fa81ab39c4d92646"
MIN_AVAILABLE_GB=8

# die prints a message to stderr and exits.
die() {
	echo "bench: $*" >&2
	exit 1
}

# log prints a progress line to stderr.
log() {
	echo "bench: $*" >&2
}

# wait_for_memory blocks until the machine has at least MIN_AVAILABLE_GB of available memory.
wait_for_memory() {
	local avail
	while true; do
		avail="$(awk '/^MemAvailable:/ { printf "%d", $2 / 1048576 }' /proc/meminfo)"
		if [ "${avail}" -ge "${MIN_AVAILABLE_GB}" ]; then
			return
		fi
		log "only ${avail} GB of memory available, waiting for ${MIN_AVAILABLE_GB} GB"
		sleep 30
	done
}

# check_requirements fails early when a required tool is missing or has the wrong version.
check_requirements() {
	local cmd
	for cmd in go git docker python3 curl sha256sum; do
		command -v "${cmd}" >/dev/null 2>&1 || die "${cmd} is required"
	done
	[ -x /usr/bin/time ] || die "/usr/bin/time (GNU time) is required to measure wall time and peak memory"
	command -v "${SEMGREP}" >/dev/null 2>&1 || die "semgrep is required (pip install semgrep==${SEMGREP_VERSION})"
	local version
	version="$("${SEMGREP}" --version 2>/dev/null | tail -n 1)"
	if [ "${version}" != "${SEMGREP_VERSION}" ]; then
		if [ "${SEMGREP_ANY_VERSION:-0}" = "1" ]; then
			log "Semgrep ${version} found, ${SEMGREP_VERSION} expected; continuing because SEMGREP_ANY_VERSION=1"
		else
			die "Semgrep ${SEMGREP_VERSION} expected, found '${version}'. Install it with: pip install semgrep==${SEMGREP_VERSION}, or set SEMGREP_ANY_VERSION=1"
		fi
	fi
	docker info >/dev/null 2>&1 || die "docker must be usable by the current user"
}

# fetch_dvwa clones DVWA once and checks out the pinned commit.
fetch_dvwa() {
	if [ "$(git -C "${WORK}/dvwa" rev-parse HEAD 2>/dev/null)" != "${DVWA_COMMIT}" ]; then
		log "fetching DVWA at ${DVWA_COMMIT}"
		rm -rf "${WORK}/dvwa"
		git init --quiet "${WORK}/dvwa"
		git -C "${WORK}/dvwa" fetch --quiet --depth 1 "${DVWA_URL}" "${DVWA_COMMIT}"
		git -C "${WORK}/dvwa" checkout --quiet --detach FETCH_HEAD
	fi
	[ "$(git -C "${WORK}/dvwa" rev-parse HEAD)" = "${DVWA_COMMIT}" ] || die "DVWA is not at ${DVWA_COMMIT}"
}

# build_sink_php builds the analyzer from this checkout.
build_sink_php() {
	log "building sink-php"
	(cd "${REPO_DIR}" && go build -o "${WORK}/bin/sink-php" ./cmd/sink-php)
	"${WORK}/bin/sink-php" --version >"${WORK}/results/sink-php.version"
}

# install_psalm installs the pinned Psalm into the work directory with Composer in Docker.
install_psalm() {
	mkdir -p "${WORK}/psalm"
	cp "${BENCH_DIR}/psalm/composer.json" "${BENCH_DIR}/psalm/composer.lock" "${WORK}/psalm/"
	cp "${BENCH_DIR}/psalm/psalm.xml" "${WORK}/psalm.xml"
	if [ ! -x "${WORK}/psalm/vendor/bin/psalm" ]; then
		log "installing Psalm"
		wait_for_memory
		docker run --rm --memory 8g -u "$(id -u):$(id -g)" -e COMPOSER_HOME=/tmp/composer \
			-v "${WORK}/psalm:/tool" -w /tool "${PSALM_IMAGE}" \
			composer install --no-interaction --no-scripts --no-plugins --no-progress --quiet
	fi
	docker run --rm --memory 8g -u "$(id -u):$(id -g)" -v "${WORK}/psalm:/tool:ro" "${PSALM_IMAGE}" \
		php /tool/vendor/bin/psalm --version >"${WORK}/results/psalm.version"
}

# fetch_semgrep_rules downloads the registry packs once and records their SHA-256.
fetch_semgrep_rules() {
	mkdir -p "${WORK}/semgrep-rules"
	local pack
	for pack in "${SEMGREP_PACKS[@]}"; do
		if [ ! -s "${WORK}/semgrep-rules/${pack}.yaml" ]; then
			log "downloading Semgrep pack p/${pack}"
			curl -sSfL -A "semgrep/${SEMGREP_VERSION}" -o "${WORK}/semgrep-rules/${pack}.yaml" "https://semgrep.dev/c/p/${pack}"
		fi
	done
	(cd "${WORK}/semgrep-rules" && sha256sum ./*.yaml) >"${WORK}/results/semgrep-rules.sha256"
	if ! diff -q <(sort "${BENCH_DIR}/semgrep-rules.sha256") <(sort "${WORK}/results/semgrep-rules.sha256") >/dev/null; then
		log "the Semgrep packs differ from the ones recorded in bench/semgrep-rules.sha256; registry packs are not pinned, results may differ"
	fi
	"${SEMGREP}" --version 2>/dev/null | tail -n 1 >"${WORK}/results/semgrep.version"
}

# run_sink_php scans a directory with sink-php.
# $1: directory to scan, $2: output directory, $3: file for the time -v report.
run_sink_php() {
	local status=0
	(cd "$1" && /usr/bin/time -v -o "$3" \
		"${WORK}/bin/sink-php" scan . --format sarif -o "$2/sink-php.sarif") || status=$?
	# Exit status 1 means findings were reported.
	[ "${status}" -le 1 ] || die "sink-php failed with status ${status} on $1"
}

# run_psalm runs Psalm's taint analysis on a directory in Docker. The directory is mounted read-only.
# $1: directory to scan, $2: output directory, $3: file for the time -v report.
run_psalm() {
	local status=0
	docker run --rm --memory 8g -u "$(id -u):$(id -g)" \
		-v "${WORK}/psalm:/tool:ro" -v "$1:/work/src:ro" \
		-v "${WORK}/psalm.xml:/work/psalm.xml:ro" -v "$(dirname "$3"):/time" \
		-w /work "${PSALM_IMAGE}" \
		/usr/bin/time -v -o "/time/$(basename "$3")" \
		php /tool/vendor/bin/psalm --config=/work/psalm.xml --taint-analysis --threads=4 --no-cache \
		--no-progress --output-format=json >"$2/psalm.json" 2>"$2/psalm.log" || status=$?
	# Exit status 2 means issues were reported.
	[ "${status}" -eq 0 ] || [ "${status}" -eq 2 ] || die "Psalm failed with status ${status} on $1, see $2/psalm.log"
}

# run_semgrep scans a directory with Semgrep CE and the downloaded packs.
# $1: directory to scan, $2: output directory, $3: file for the time -v report.
run_semgrep() {
	local args=() pack
	for pack in "${SEMGREP_PACKS[@]}"; do
		args+=(--config "${WORK}/semgrep-rules/${pack}.yaml")
	done
	(cd "$1" && /usr/bin/time -v -o "$3" \
		"${SEMGREP}" scan --metrics=off --disable-version-check --quiet -j 4 "${args[@]}" \
		--json -o "$2/semgrep.json" .) || die "Semgrep failed on $1"
}

# normalize writes findings.csv in an output directory. $1: scanned directory, $2: output directory.
normalize() {
	python3 -I "${BENCH_DIR}/normalize.py" --root "$1" \
		--sink-php "$2/sink-php.sarif" --psalm "$2/psalm.json" --semgrep "$2/semgrep.json" \
		-o "$2/findings.csv"
}

# bench_dvwa runs the three tools RUNS times on DVWA and scores the last run.
bench_dvwa() {
	local out="${WORK}/results" i tool
	rm -f "${out}/time/"*.txt
	for i in $(seq 1 "${RUNS}"); do
		for tool in sink-php psalm semgrep; do
			wait_for_memory
			log "DVWA, run ${i}/${RUNS}: ${tool}"
			"run_${tool//-/_}" "${WORK}/dvwa" "${out}" "${out}/time/${tool}.${i}.txt"
		done
	done
	normalize "${WORK}/dvwa" "${out}"
	python3 -I "${BENCH_DIR}/score.py" \
		--truth "${BENCH_DIR}/dvwa-truth.csv" --triage "${BENCH_DIR}/dvwa-triage.csv" \
		--findings "${out}/findings.csv" --times "${out}/time" \
		--json "${out}/score.json" --verdicts "${out}/verdicts.csv"
}

# bench_cves runs the three tools once on each vulnerable reproduction in testdata/cves
# and reports which tool reports the flow of the advisory.
bench_cves() {
	local dir id out tool
	for dir in "${REPO_DIR}"/testdata/cves/*/vulnerable; do
		id="$(basename "$(dirname "${dir}")")"
		out="${WORK}/cves/${id}"
		mkdir -p "${out}"
		for tool in sink-php psalm semgrep; do
			wait_for_memory
			log "${id}: ${tool}"
			"run_${tool//-/_}" "${dir}" "${out}" "${out}/${tool}.time.txt"
		done
		normalize "${dir}" "${out}"
	done
	python3 -I "${BENCH_DIR}/cves.py" --corpus "${REPO_DIR}/testdata/cves" --results "${WORK}/cves" \
		--json "${WORK}/cves/cves.json"
}

# main runs every step in order.
main() {
	check_requirements
	mkdir -p "${WORK}/bin" "${WORK}/results/time"
	fetch_dvwa
	build_sink_php
	install_psalm
	fetch_semgrep_rules
	bench_dvwa
	bench_cves
}

main "$@"
