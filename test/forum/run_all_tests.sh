#!/bin/bash

# ============================================================================
# X/FORUM MODULE E2E TEST SUITE
# ============================================================================
# This script runs all forum module e2e tests in sequence.
#
# Usage:
#   ./run_all_tests.sh              # Run all tests
#   ./run_all_tests.sh --no-setup   # Skip account setup
#   ./run_all_tests.sh --no-post    # Skip post tests
#   ./run_all_tests.sh --no-sentinel # Skip sentinel tests
#   ./run_all_tests.sh --no-bounty   # Skip bounty tests
#   ./run_all_tests.sh --no-moderation # Skip moderation tests
#
# Prerequisites:
#   - sparkdreamd chain running locally
#   - Alice account with SPARK and DREAM
#   - x/rep module functional (for membership)
# ============================================================================

set -e

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/../lib/denoms.sh"
source "$SCRIPT_DIR/../check_testparams.sh"
source "$SCRIPT_DIR/../_timing.sh"
BINARY="sparkdreamd"

# Wall-clock timing for the suite — captured here so the summary's
# "Started" line reflects when the runner was invoked, not when the
# first test fired.
SUITE_START_EPOCH=$(timing_now_epoch)
SUITE_START_HUMAN=$(timing_now_human)

# Parse command line arguments
RUN_SETUP=true
RUN_POST=true
RUN_SENTINEL=true
RUN_BOUNTY=true
RUN_MODERATION=true
RUN_APPEALS=true
RUN_ADVANCED=true
RUN_ARCHIVE=true
RUN_OPERATIONAL_PARAMS=true
RUN_ANON=true
RUN_MAKE_PERMANENT=true
RUN_PROMOTION_QUEUE=true
RUN_PROMOTER_WARNING=true
RUN_CONTENT_REP=true
# Master gate for the entire test-execution loop. Three later invocations
# (pause_flags_test, content_status_test, archive_cycle_test) sit at column
# 0 with no per-test gate; this master flag lets `--no-tests` skip them too,
# preventing state drift in the `--restore-setup --no-tests` workflow.
RUN_TESTS=true
SAVE_SETUP=false
RESTORE_SETUP=false

AUTO_SNAPSHOT=true
for arg in "$@"; do
    case $arg in
        --no-setup)
            RUN_SETUP=false
            ;;
        --no-post)
            RUN_POST=false
            ;;
        --no-sentinel)
            RUN_SENTINEL=false
            ;;
        --no-bounty)
            RUN_BOUNTY=false
            ;;
        --no-moderation)
            RUN_MODERATION=false
            ;;
        --no-appeals)
            RUN_APPEALS=false
            ;;
        --no-advanced)
            RUN_ADVANCED=false
            ;;
        --no-archive)
            RUN_ARCHIVE=false
            ;;
        --no-operational-params)
            RUN_OPERATIONAL_PARAMS=false
            ;;
        --no-anon)
            RUN_ANON=false
            ;;
        --no-make-permanent)
            RUN_MAKE_PERMANENT=false
            ;;
        --no-promotion-queue)
            RUN_PROMOTION_QUEUE=false
            ;;
        --no-promoter-warning)
            RUN_PROMOTER_WARNING=false
            ;;
        --no-content-rep)
            RUN_CONTENT_REP=false
            ;;
        --only-setup)
            RUN_POST=false
            RUN_SENTINEL=false
            RUN_BOUNTY=false
            RUN_MODERATION=false
            RUN_APPEALS=false
            RUN_ADVANCED=false
            RUN_ARCHIVE=false
            RUN_OPERATIONAL_PARAMS=false
            RUN_ANON=false
            RUN_MAKE_PERMANENT=false
            RUN_PROMOTION_QUEUE=false
            RUN_PROMOTER_WARNING=false
            RUN_CONTENT_REP=false
            ;;
        --save-setup)
            SAVE_SETUP=true
            RUN_SETUP=true
            RUN_POST=false
            RUN_SENTINEL=false
            RUN_BOUNTY=false
            RUN_MODERATION=false
            RUN_APPEALS=false
            RUN_ADVANCED=false
            RUN_ARCHIVE=false
            RUN_OPERATIONAL_PARAMS=false
            RUN_ANON=false
            RUN_MAKE_PERMANENT=false
            RUN_PROMOTION_QUEUE=false
            RUN_PROMOTER_WARNING=false
            RUN_CONTENT_REP=false
            ;;
        --restore-setup)
            RESTORE_SETUP=true
            RUN_SETUP=false
            ;;
        --no-tests)
            RUN_TESTS=false
            RUN_POST=false
            RUN_SENTINEL=false
            RUN_BOUNTY=false
            RUN_MODERATION=false
            RUN_APPEALS=false
            RUN_ADVANCED=false
            RUN_ARCHIVE=false
            RUN_OPERATIONAL_PARAMS=false
            RUN_ANON=false
            RUN_MAKE_PERMANENT=false
            RUN_PROMOTION_QUEUE=false
            RUN_PROMOTER_WARNING=false
            RUN_CONTENT_REP=false
            ;;
        --help|-h)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --no-setup       Skip account setup"
            echo "  --no-post        Skip post tests"
            echo "  --no-sentinel    Skip sentinel tests"
            echo "  --no-bounty      Skip bounty tests"
            echo "  --no-moderation  Skip moderation tests"
            echo "  --no-appeals     Skip appeals tests"
            echo "  --no-advanced    Skip advanced tests"
            echo "  --no-archive     Skip archive tests"
            echo "  --no-operational-params  Skip operational params tests"
            echo "  --no-anon        Skip anonymous action tests (via x/shield)"
            echo "  --no-make-permanent  Skip make-post-permanent tests"
            echo "  --no-promotion-queue Skip membership-driven promotion-queue tests"
            echo "  --no-promoter-warning Skip promoter-warning + author-rep-slash on unappealed-hide tests"
            echo "  --no-content-rep Skip content reputation (backing a post) e2e"
            echo "  --only-setup     Run only setup (skip all tests)"
            echo "  --save-setup     Run setup, save chain state, then exit"
            echo "  --restore-setup  Restore saved setup state, then run tests"
            echo "  --no-auto-snapshot Disable auto-snapshot (run setup every time, no caching)"
            echo "  --no-tests       Skip all tests (use with --restore-setup for manual testing)"
            echo "  --help, -h       Show this help message"
            echo ""
            echo "Workflow for fast iteration:"
            echo "  1. bash $0 --save-setup      # One-time: run setup and save state"
            echo "  2. bash $0 --restore-setup   # Restore and run tests (repeatable)"
            echo ""
            echo "Workflow for manual testing:"
            echo "  bash $0 --restore-setup --no-tests  # Restore state, start chain, exit"
            exit 0
            ;;
        --no-auto-snapshot)
            AUTO_SNAPSHOT=false
            ;;
        *)
            echo "Unknown option: $arg"
            echo "Use --help for usage information"
            exit 1
            ;;
    esac
done


# Auto-snapshot: when no explicit save/restore flag is passed, reuse an
# existing fresh snapshot or save one after setup. See test/_auto_snapshot.sh.
source "$SCRIPT_DIR/../_auto_snapshot.sh"
auto_snapshot_pre
echo "============================================================================"
echo "                    X/FORUM MODULE E2E TEST SUITE"
echo "============================================================================"
echo ""

# ============================================================================
# Pre-flight checks
# ============================================================================
echo "--- PRE-FLIGHT CHECKS ---"
echo ""

# Check if binary exists
if ! command -v $BINARY &> /dev/null; then
    echo "ERROR: $BINARY not found in PATH"
    exit 1
fi
echo "  Binary: OK ($BINARY)"

# Skip chain running check for restore-setup (it will start the chain)
if [ "$RESTORE_SETUP" = true ]; then
    echo "  Restore mode: Chain will be stopped and restarted during restore"
else
    # Check if chain is running
    if ! $BINARY status &> /dev/null; then
        echo "ERROR: Chain is not running"
        echo "  Start chain: $BINARY start"
        exit 1
    fi
    echo "  Chain: OK (running)"

    # Check if Alice account exists
    ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test 2>/dev/null || echo "")
    if [ -z "$ALICE_ADDR" ]; then
        echo "ERROR: Alice account not found"
        echo "  Create: $BINARY keys add alice --keyring-backend test"
        exit 1
    fi
    echo "  Alice: OK ($ALICE_ADDR)"

    # Check Alice balance
    ALICE_BALANCE=$($BINARY query bank balances $ALICE_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '.balances[] | select(.denom==$denom) | .amount' || echo "0")
    if [ "$ALICE_BALANCE" -lt 1000000 ]; then
        echo "WARNING: Alice has low SPARK balance: $ALICE_BALANCE uspark"
    fi
    echo "  Balance: $ALICE_BALANCE uspark"
fi

echo ""
echo "Pre-flight checks passed!"
echo ""

# ============================================================================
# Restore Setup (if requested)
# ============================================================================
if [ "$RESTORE_SETUP" = true ]; then
    echo "============================================================================"
    echo "RESTORING SAVED SETUP STATE"
    echo "============================================================================"
    echo ""

    SNAPSHOT_PATH="$SCRIPT_DIR/snapshots/post-setup"
    RESTORE_SCRIPT="$SNAPSHOT_PATH/restore.sh"

    if [ ! -f "$RESTORE_SCRIPT" ]; then
        echo "Snapshot 'post-setup' not found at: $SNAPSHOT_PATH"
        echo "   Run with --save-setup first to create the snapshot"
        exit 1
    fi

    echo "Restoring chain state from 'post-setup' snapshot..."
    echo "Snapshot location: $SNAPSHOT_PATH"
    echo ""

    # Run the restore script (stops chain, restores data, but doesn't restart)
    bash "$RESTORE_SCRIPT"
    RESTORE_EXIT_CODE=$?

    if [ $RESTORE_EXIT_CODE -ne 0 ]; then
        echo "Failed to restore setup state (exit code: $RESTORE_EXIT_CODE)"
        exit 1
    fi

    echo ""
    echo "Setup state restored successfully"
    echo ""

    # Load .test_env from restored state
    if [ -f "$SCRIPT_DIR/.test_env" ]; then
        source "$SCRIPT_DIR/.test_env"
        echo "Loaded test environment from restored snapshot"
    else
        echo "Warning: .test_env not found in restored snapshot"
    fi

    echo ""
    echo "Starting chain..."

    # Start chain directly with sparkdreamd (not ignite, to avoid interactive UI issues)
    $BINARY start --home ~/.sparkdream > /tmp/chain_after_restore.log 2>&1 &
    CHAIN_PID=$!

    echo "   Chain starting in background (PID: $CHAIN_PID)"
    echo "   Waiting for chain to be ready..."

    # Wait for chain to be accessible (max 30 seconds)
    MAX_ATTEMPTS=30
    ATTEMPT=0
    while [ $ATTEMPT -lt $MAX_ATTEMPTS ]; do
        if $BINARY status &> /dev/null; then
            BLOCK_HEIGHT=$($BINARY status 2>&1 | jq -r '.sync_info.latest_block_height')
            echo "Chain is running (block height: $BLOCK_HEIGHT)"
            break
        fi
        ATTEMPT=$((ATTEMPT + 1))
        sleep 1
    done

    # Final check
    if ! $BINARY status &> /dev/null; then
        echo "Chain failed to start after 30 seconds"
        echo "   Check logs: tail -f /tmp/chain_after_restore.log"
        exit 1
    fi

    echo ""

    # `--restore-setup --no-tests`: the user wants a fresh post-setup chain
    # to run a specific test against — don't fall through into the test
    # loop, which would drift state via the un-gated tests further down
    # (pause_flags, content_status, archive_cycle).
    if [ "$RUN_TESTS" != true ]; then
        BLOCK_HEIGHT=$($BINARY status 2>&1 | jq -r '.sync_info.latest_block_height')
        echo "============================================================================"
        echo "  RESTORE COMPLETE — TEST EXECUTION SKIPPED (--no-tests)"
        echo "============================================================================"
        echo ""
        echo "  Chain home:   $HOME/.sparkdream"
        echo "  Block height: $BLOCK_HEIGHT"
        echo "  Test env:     $SCRIPT_DIR/.test_env  (already sourced)"
        echo "  Chain log:    /tmp/chain_after_restore.log"
        echo ""
        echo "  Run any specific test against the freshly restored state:"
        echo "    bash $SCRIPT_DIR/post_test.sh"
        echo "    bash $SCRIPT_DIR/<other_test>.sh"
        echo ""
        echo "  Stop the chain when done:"
        echo "    pkill -f 'sparkdreamd start --home $HOME/.sparkdream'"
        echo ""
        exit 0
    fi
fi

# ============================================================================
# Test Results Tracking
# ============================================================================
TESTS_RUN=0
TESTS_PASSED=0
TESTS_FAILED=0
declare -a FAILED_TESTS

# Per-test timing — populated by run_test, consumed by the summary block.
declare -a TIMED_NAMES=()
declare -a TIMED_RESULTS=()
declare -a TIMED_DURATIONS_S=()

run_test() {
    local TEST_NAME=$1
    local TEST_SCRIPT=$2

    echo "============================================================================"
    echo "RUNNING: $TEST_NAME"
    echo "============================================================================"
    echo ""

    TESTS_RUN=$((TESTS_RUN + 1))

    local _t0 _t1 _dur_s _dur
    _t0=$(timing_now_epoch)
    if bash "$SCRIPT_DIR/$TEST_SCRIPT"; then
        _t1=$(timing_now_epoch)
        _dur_s=$((_t1 - _t0))
        _dur=$(timing_format_duration "$_dur_s")
        TESTS_PASSED=$((TESTS_PASSED + 1))
        TIMED_NAMES+=("$TEST_NAME")
        TIMED_RESULTS+=("PASS")
        TIMED_DURATIONS_S+=("$_dur_s")
        echo ""
        echo ">>> $TEST_NAME: PASSED ($_dur) <<<"
    else
        _t1=$(timing_now_epoch)
        _dur_s=$((_t1 - _t0))
        _dur=$(timing_format_duration "$_dur_s")
        TESTS_FAILED=$((TESTS_FAILED + 1))
        FAILED_TESTS+=("$TEST_NAME")
        TIMED_NAMES+=("$TEST_NAME")
        TIMED_RESULTS+=("FAIL")
        TIMED_DURATIONS_S+=("$_dur_s")
        echo ""
        echo ">>> $TEST_NAME: FAILED ($_dur) <<<"
    fi

    echo ""
    sleep 2
}

# ============================================================================
# Run Tests
# ============================================================================

# Setup (always first if enabled)
if [ "$RUN_SETUP" = true ]; then
    run_test "Account Setup" "setup_test_accounts.sh"

    # Auto-save the post-setup snapshot if AUTO_SNAPSHOT was set and
    # no fresh snapshot existed at the start of this run.
    auto_snapshot_post

    # If --save-setup mode, save chain state and exit
    if [ "$SAVE_SETUP" = true ]; then
        echo "============================================================================"
        echo "SAVING CHAIN STATE"
        echo "============================================================================"
        echo ""

        SNAPSHOT_SCRIPT="$SCRIPT_DIR/../snapshot_datadir.sh"
        if [ ! -f "$SNAPSHOT_SCRIPT" ]; then
            echo "snapshot_datadir.sh not found at $SNAPSHOT_SCRIPT"
            echo "   Cannot save chain state"
            exit 1
        fi

        echo "Saving chain state to 'post-setup' snapshot..."
        bash "$SNAPSHOT_SCRIPT" post-setup "$SCRIPT_DIR/snapshots"
        SAVE_EXIT_CODE=$?

        if [ $SAVE_EXIT_CODE -ne 0 ]; then
            echo "Failed to save chain state (exit code: $SAVE_EXIT_CODE)"
            exit 1
        fi

        # Record the snapshot fingerprint alongside the data, exactly as the
        # auto-snapshot path does (test/_auto_snapshot.sh). Without it
        # _snapshot_is_fresh and run_parallel's module_snapshot_is_fresh both
        # treat the snapshot as stale and re-run setup from scratch every time,
        # so a snapshot saved through this documented workflow was never
        # actually reused.
        source "$SCRIPT_DIR/../_snapshot_fingerprint.sh"
        snapshot_write_fingerprint "$SCRIPT_DIR/snapshots/post-setup" "$SCRIPT_DIR/setup_test_accounts.sh"

        echo ""
        echo "============================================================================"
        echo "SAVE-SETUP MODE COMPLETE"
        echo "============================================================================"
        echo ""
        echo "Setup completed and chain state saved to 'post-setup' snapshot"
        echo ""
        echo "Snapshot location: $SCRIPT_DIR/snapshots/post-setup"
        echo ""
        echo "To run tests from this saved state:"
        echo "  bash test/forum/run_all_tests.sh --restore-setup"
        echo ""
        echo "The restore-setup option will:"
        echo "  1. Stop the chain and restore the saved state"
        echo "  2. Restart the chain automatically"
        echo "  3. Run all integration tests"
        echo "  4. Can be repeated for fast iteration"
        echo ""
        exit 0
    fi
else
    echo "Skipping account setup (--no-setup)"
    echo ""

    # Verify .test_env exists if we're not restoring
    if [ "$RESTORE_SETUP" != true ] && [ ! -f "$SCRIPT_DIR/.test_env" ]; then
        echo "Warning: Test environment not found (.test_env missing)"
        echo "   Run without --no-setup flag to create it"
    fi
fi


# Post tests
if [ "$RUN_POST" = true ]; then
    run_test "Post Tests" "post_test.sh"
    # tag_test.sh exercises the create+edit usage-count bookkeeping in x/rep
    # via forum CreatePost/EditPost. It depends on a category being present
    # (post_test.sh creates one if absent), so it lives in the same phase.
    run_test "Tag Tests" "tag_test.sh"
    # Media labels / withholding / post-content / media rules
    # (docs/content-scanning.md); needs the same category.
    if [ -f "$SCRIPT_DIR/media_test.sh" ]; then
        run_test "Media Label Tests" "media_test.sh"
    fi
else
    echo "Skipping post tests (--no-post)"
    echo ""
fi

# Sentinel tests
if [ "$RUN_SENTINEL" = true ]; then
    run_test "Sentinel Tests" "sentinel_test.sh"
    run_test "Sentinel Limit Tests" "sentinel_limit_test.sh"
    # accepted_reply_test.sh exercises the sentinel curation-proposal flow
    # (MsgMarkAcceptedReply propose branch + confirm/reject + SentinelActivity
    # counters). Depends on sentinel_test.sh having bonded sentinel1.
    run_test "Accepted Reply Curation Tests" "accepted_reply_test.sh"
else
    echo "Skipping sentinel tests (--no-sentinel)"
    echo ""
fi

# Bounty tests
if [ "$RUN_BOUNTY" = true ]; then
    run_test "Bounty Tests" "bounty_test.sh"
else
    echo "Skipping bounty tests (--no-bounty)"
    echo ""
fi

# Moderation tests
if [ "$RUN_MODERATION" = true ]; then
    run_test "Moderation Tests" "moderation_test.sh"
else
    echo "Skipping moderation tests (--no-moderation)"
    echo ""
fi

# Appeals tests
if [ "$RUN_APPEALS" = true ]; then
    run_test "Appeals Tests" "appeals_test.sh"
    # unhide_post_test.sh exercises the user-driven reverse of MsgHidePost
    # (sentinel self-correct + council override) alongside the appeal flow;
    # keep it in the same phase so it benefits from the appeals --no-* gate.
    run_test "Unhide Post Tests" "unhide_post_test.sh"
    # moderation_authority_test.sh exercises the shared ModerationAuthority field
    # on hide/lock/move, disambiguating the sentinel-vs-council path when one
    # account holds both roles. It bonds alice (the harness council authority) as
    # a sentinel, so keep it after the appeal flow where sentinel bonding is
    # already warmed up.
    run_test "Moderation Authority Tests" "moderation_authority_test.sh"
    # pin_dispute_test.sh strictly exercises the sentinel reply-pin dispute flow
    # (REPLY_PIN GovActionAppeal). Depends on sentinel_test.sh having bonded
    # sentinel1; lives in the appeals phase as a moderation-appeal flow.
    run_test "Pin Dispute Tests" "pin_dispute_test.sh"
    # sentinel_accuracy_window_test.sh resolves hide appeals (UPHELD) via the
    # Operations Committee and asserts the resolution lands in the sentinel's
    # rolling accuracy ring (SentinelActivity.accuracy_window), bucketed per reward
    # epoch and advancing across an epoch boundary. Depends on the appeal-resolution
    # path, so it belongs in the appeals phase. Resolves are UPHELD-only so the
    # shared sentinel1 is never left in an overturn cooldown for later tests.
    run_test "Sentinel Accuracy Window Tests" "sentinel_accuracy_window_test.sh"
    # unbond_moderation_test.sh proves the bond-quantity eligibility gate end to
    # end: a partial-unbonding sentinel (staying bond above the floor) can still
    # hide, and a bond top-up is accepted mid-unbond (incremental rebond). Uses
    # the dedicated `moderator` account so it never contaminates sentinel1.
    run_test "Unbond Moderation Tests" "unbond_moderation_test.sh"
else
    echo "Skipping appeals tests (--no-appeals)"
    echo ""
fi

# Advanced tests
if [ "$RUN_ADVANCED" = true ]; then
    run_test "Advanced Tests" "advanced_test.sh"
else
    echo "Skipping advanced tests (--no-advanced)"
    echo ""
fi

# Archive tests
if [ "$RUN_ARCHIVE" = true ]; then
    run_test "Archive Tests" "archive_test.sh"
else
    echo "Skipping archive tests (--no-archive)"
    echo ""
fi

# Operational params tests
if [ "$RUN_OPERATIONAL_PARAMS" = true ]; then
    run_test "Operational Params Tests" "operational_params_test.sh"
else
    echo "Skipping operational params tests (--no-operational-params)"
    echo ""
fi

# Anonymous action tests (via x/shield)
if [ "$RUN_ANON" = true ]; then
    run_test "Anonymous Action Tests" "anon_test.sh"
else
    echo "Skipping anonymous action tests (--no-anon)"
    echo ""
fi

# MakePostPermanent (lifecycle promotion). Exercises the strict separation
# between pin (display marker) and make-permanent (lifecycle change).
if [ "$RUN_MAKE_PERMANENT" = true ]; then
    run_test "Make-Permanent Tests" "make_permanent_test.sh"
else
    echo "Skipping make-permanent tests (--no-make-permanent)"
    echo ""
fi

# Membership-driven promotion queue. Verifies that AfterMemberAdmitted
# enqueues the new member and the EndBlocker drain flips their pre-
# admission ephemeral content to permanent within a couple of blocks.
if [ "$RUN_PROMOTION_QUEUE" = true ]; then
    run_test "Promotion Queue Tests" "promotion_queue_test.sh"
else
    echo "Skipping promotion-queue tests (--no-promotion-queue)"
    echo ""
fi

# Promoter warning + author rep slash on unappealed hide. Verifies the
# two accountability hooks in ExpireHiddenPosts: a MemberWarning is
# issued against the member who called MsgMakePostPermanent on a post
# that the community later rejected via sentinel hide, and the author's
# per-tag rep is deducted (smoke-tested via the absence of errors in
# the deduct loop). Depends on sentinel_test.sh having bonded sentinel1.
if [ "$RUN_PROMOTER_WARNING" = true ]; then
    run_test "Promoter Warning Tests" "promoter_warning_test.sh"
else
    echo "Skipping promoter-warning tests (--no-promoter-warning)"
    echo ""
fi

# Content reputation e2e: backing a post is the x/rep content conviction
# stake, which also earns the post's author per-tag reputation each rep
# epoch (counted toward PROVISIONAL + ESTABLISHED only). Covers the tag
# fallbacks (thread root, then the "untagged" bucket), the ESTABLISHED
# staker gate and the clawback when a hide stands. Depends on
# sentinel_test.sh having bonded sentinel1 for the hide.
if [ "$RUN_CONTENT_REP" = true ]; then
    run_test "Content Reputation Tests" "content_rep_test.sh"
else
    echo "Skipping content reputation tests (--no-content-rep)"
    echo ""
fi

# Always-on tests below have no per-test --no-X flag. Wrap in the master
# RUN_TESTS guard so `--no-tests` skips them too — the early exit in the
# restore branch handles `--restore-setup --no-tests`; this defends against
# `--no-tests` without `--restore-setup`.
if [ "$RUN_TESTS" = true ]; then
    # Member polls (spec section 18): open / vote / cancel, the trust-level
    # gates, the deadline close and vote pruning, secret ballots via x/shield.
    # alice uses her whole daily opening allowance here, so nothing else in
    # the suite opens polls as alice.
    run_test "Member Poll Tests" "poll_test.sh"

    # Discussion subjects (spec section 19): threads about other content,
    # attaching a thread after the fact, pins, on-read resolution.
    run_test "Discussion Subject Tests" "discussion_test.sh"

    # Pause flags tests (P1)
    run_test "Pause Flags Tests" "pause_flags_test.sh"

    # Content status gates tests (P2)
    run_test "Content Status Gates Tests" "content_status_test.sh"

    # Archive cycle limit tests (P3)
    run_test "Archive Cycle Limit Tests" "archive_cycle_test.sh"
fi

# ============================================================================
# Final Summary
# ============================================================================
echo "============================================================================"
echo "                         TEST SUITE SUMMARY"
echo "============================================================================"
echo ""

# Wall-clock summary (Started/Ended/Duration), captured by the helper.
SUITE_END_EPOCH=$(timing_now_epoch)
SUITE_END_HUMAN=$(timing_now_human)
timing_print_summary_block "$SUITE_START_EPOCH" "$SUITE_END_EPOCH" \
    "$SUITE_START_HUMAN" "$SUITE_END_HUMAN"
echo ""

echo "  Tests Run:    $TESTS_RUN"
echo "  Tests Passed: $TESTS_PASSED"
echo "  Tests Failed: $TESTS_FAILED"
echo ""

# Per-test timings table (in execution order).
if [ ${#TIMED_NAMES[@]} -gt 0 ]; then
    timing_print_per_test_table TIMED_RESULTS TIMED_DURATIONS_S TIMED_NAMES
    echo ""
fi

if [ $TESTS_FAILED -gt 0 ]; then
    echo "Failed Tests:"
    for test in "${FAILED_TESTS[@]}"; do
        echo "  - $test"
    done
    echo ""
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
else
    echo ">>> ALL TESTS PASSED <<<"
fi

echo ""
echo "============================================================================"
echo ""
