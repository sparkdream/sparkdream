#!/bin/bash
# ============================================================================
# APP SIMULATIONS ON SEEDS THAT RUN TO THE END
# ============================================================================
# Runs the four app simulation tests (app/sim_test.go) on a fixed list of
# seeds and fails unless every one of them PASSES.
#
# Why a fixed list. The Cosmos SDK simulator draws its own parameters from the
# seed, among them how often it submits double-sign evidence. Evidence
# tombstones a validator for good, so on a seed with a high rate the mock
# validator set empties part-way through and the SDK ends the run with
# t.Skip("skipping: empty validator set"). go test reports that as `ok`.
# Nothing is checked on such a run: no import/export comparison, no
# end-of-run invariants. The default seed of `ignite chain simulate` (42) is
# one of them: in its first 135 blocks the simulator files 204 evidence
# events and removes 154 validators while 6 join. A run that skips is
# therefore treated here as a failure of the seed list, not as a pass.
#
# The list goes stale. Which seeds complete depends on the random stream, and
# every simulation operation added or reweighted shifts it. When a listed
# seed starts to skip, pick replacements with --scan and update SIM_SEEDS
# below.
#
# Usage:
#   test/run_simulations.sh                 # four tests x the default seeds
#   test/run_simulations.sh --scan 1 30     # which seeds in 1..30 complete?
#   SIM_SEEDS="7 12" test/run_simulations.sh
#   SIM_TESTS="TestAppImportExport" test/run_simulations.sh
#
# Environment:
#   SIM_SEEDS       seeds to run                 (default: 7 12 13)
#   SIM_BLOCKS      blocks per run               (default: 200, ignite's default)
#   SIM_BLOCK_SIZE  operations per block         (default: 30, ignite's default)
#   SIM_TESTS       tests to run                 (default: all four)
#   SIM_LOG_DIR     where the per-run logs go    (default: a temp directory)
#
# Exit 0 only when every run passed. Takes about 30 minutes for the defaults;
# TestAppStateDeterminism is the long one.
# ============================================================================

set -u

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
cd "$SCRIPT_DIR/.." || exit 1

SIM_SEEDS="${SIM_SEEDS:-7 12 13}"
SIM_BLOCKS="${SIM_BLOCKS:-200}"
SIM_BLOCK_SIZE="${SIM_BLOCK_SIZE:-30}"
SIM_TESTS="${SIM_TESTS:-TestFullAppSimulation TestAppImportExport TestAppSimulationAfterImport TestAppStateDeterminism}"
SIM_LOG_DIR="${SIM_LOG_DIR:-$(mktemp -d -t sparkdream-sim-XXXXXX)}"
mkdir -p "$SIM_LOG_DIR"

# run_sim <test> <seed>: sets RESULT to PASS, FAIL, SKIP or NO_RESULT and
# DETAIL to the line that explains anything but a pass.
run_sim() {
    local t=$1 seed=$2
    local log="$SIM_LOG_DIR/${t}_${seed}.log"
    go test ./app -run "^${t}\$" -Enabled=true -NumBlocks="$SIM_BLOCKS" -BlockSize="$SIM_BLOCK_SIZE" \
        -Commit=true -Seed="$seed" -v -timeout 120m 2>&1 \
        | tr '\r' '\n' \
        | sed -E 's/Simulating\.\.\. block [0-9]+\/[0-9]+, operation [0-9]+\/[0-9]+\. ?//g' \
        | grep -v '^[[:space:]]*$' > "$log"
    RESULT=$(grep -E '^--- (PASS|FAIL|SKIP)' "$log" | head -1 | awk '{print $2}' | tr -d ':')
    [ -z "$RESULT" ] && RESULT="NO_RESULT"
    DETAIL=$(grep -E 'skipping:|differs at key|panic:|Error:' "$log" | head -1 | cut -c1-160)
}

if [ "${1:-}" == "--scan" ]; then
    FROM="${2:-1}"
    TO="${3:-30}"
    echo "Scanning seeds $FROM..$TO with TestFullAppSimulation (${SIM_BLOCKS} blocks x ${SIM_BLOCK_SIZE} ops)"
    COMPLETING=""
    for seed in $(seq "$FROM" "$TO"); do
        run_sim TestFullAppSimulation "$seed"
        echo "  seed $seed: $RESULT $DETAIL"
        [ "$RESULT" == "PASS" ] && COMPLETING="$COMPLETING $seed"
    done
    echo "Seeds that run to the end:$COMPLETING"
    echo "Logs: $SIM_LOG_DIR"
    exit 0
fi

echo "App simulations: seeds [$SIM_SEEDS], ${SIM_BLOCKS} blocks x ${SIM_BLOCK_SIZE} ops"
echo "Logs: $SIM_LOG_DIR"
echo ""

FAIL_COUNT=0
STALE_SEEDS=""
for seed in $SIM_SEEDS; do
    for t in $SIM_TESTS; do
        run_sim "$t" "$seed"
        case "$RESULT" in
            PASS)
                echo "[ OK ] $t seed=$seed"
                ;;
            SKIP)
                echo "[FAIL] $t seed=$seed skipped and checked nothing: $DETAIL"
                FAIL_COUNT=$((FAIL_COUNT + 1))
                case " $STALE_SEEDS " in *" $seed "*) ;; *) STALE_SEEDS="$STALE_SEEDS $seed" ;; esac
                ;;
            *)
                echo "[FAIL] $t seed=$seed: $RESULT $DETAIL"
                echo "       log: $SIM_LOG_DIR/${t}_${seed}.log"
                FAIL_COUNT=$((FAIL_COUNT + 1))
                ;;
        esac
    done
done

echo ""
if [ -n "$STALE_SEEDS" ]; then
    echo "Seed(s)$STALE_SEEDS no longer run to the end (the simulator's validator set emptied)."
    echo "Find replacements with: test/run_simulations.sh --scan 1 30"
    echo "then update SIM_SEEDS in test/run_simulations.sh."
fi
if [ "$FAIL_COUNT" -gt 0 ]; then
    echo "FAILURES: $FAIL_COUNT simulation run(s) did not pass"
    exit 1
fi
echo "All simulation runs passed."
exit 0
