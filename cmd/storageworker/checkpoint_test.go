package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	servicetypes "sparkdream/x/service/types"
)

// checkpointRig is a rig whose operator is registered with the worker's
// wallet in its metadata, checkpointing every 100 blocks.
func checkpointRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.w.cfg.CheckpointBlocks = 100
	r.chain.opStatus = opActive
	r.chain.opMeta = base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`{"v":1,"backend":"arweave","wallets":[%q]}`, rigWallet.Address())))
	return r
}

// round is what the worker's loop does: a pass, then a checkpoint if due.
func (r *rig) round() error {
	r.t.Helper()
	r.pass()
	return r.w.checkpoint(context.Background())
}

func (r *rig) checkpoints() []*servicetypes.MsgSubmitCheckpoint {
	var out []*servicetypes.MsgSubmitCheckpoint
	for _, m := range r.chain.sent {
		if cp, ok := m.(*servicetypes.MsgSubmitCheckpoint); ok {
			out = append(out, cp)
		}
	}
	return out
}

// A running worker checkpoints the height its pass read, with its wallet as
// the root, and then only once every CheckpointBlocks blocks.
func TestWorkerCheckpointsThatItRuns(t *testing.T) {
	r := checkpointRig(t)
	if err := r.round(); err != nil {
		t.Fatal(err)
	}
	cps := r.checkpoints()
	if len(cps) != 1 {
		t.Fatalf("sent %q", r.sentTypes())
	}
	cp := cps[0]
	if cp.Operator != testOperator || cp.ServiceType != "storage-arweave" || cp.Height != 500 {
		t.Fatalf("checkpoint %+v", cp)
	}
	if got := base64.RawURLEncoding.EncodeToString(cp.Root); got != rigWallet.Address() {
		t.Fatalf("root %s is not the wallet %s", got, rigWallet.Address())
	}

	for _, h := range []int64{501, 550, 599} {
		r.chain.height = h
		if err := r.round(); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(r.checkpoints()); n != 1 {
		t.Fatalf("%d checkpoints before the next was due", n)
	}
	r.chain.height = 600
	if err := r.round(); err != nil {
		t.Fatal(err)
	}
	if cps := r.checkpoints(); len(cps) != 2 || cps[1].Height != 600 {
		t.Fatalf("checkpoints %+v", cps)
	}
}

// A restarted worker reads the chain's checkpoint and waits out the rest of
// the interval instead of paying for another at once.
func TestWorkerCheckpointAfterRestart(t *testing.T) {
	r := checkpointRig(t)
	r.chain.checkpoint = 450
	if err := r.round(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.checkpoints()); n != 0 {
		t.Fatalf("checkpointed %d blocks after the last one", 500-450)
	}
	r.chain.height = 550
	if err := r.round(); err != nil {
		t.Fatal(err)
	}
	if cps := r.checkpoints(); len(cps) != 1 || cps[0].Height != 550 {
		t.Fatalf("checkpoints %+v", cps)
	}
}

// No checkpoint is sent for an operator the chain would refuse it from, when
// they are turned off, or after a pass that failed.
func TestWorkerCheckpointSkips(t *testing.T) {
	t.Run("not registered", func(t *testing.T) {
		r := checkpointRig(t)
		r.chain.opStatus = ""
		if err := r.round(); err != nil || len(r.checkpoints()) != 0 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
		// Registered later: picked up after the retry interval, not before.
		r.chain.opStatus = opActive
		r.chain.height = 505
		if err := r.round(); err != nil || len(r.checkpoints()) != 0 {
			t.Fatalf("retried at once: err %v, sent %q", err, r.sentTypes())
		}
		r.chain.height = 500 + r.w.retryBlocks()
		if err := r.round(); err != nil || len(r.checkpoints()) != 1 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
	})
	t.Run("unbonding", func(t *testing.T) {
		r := checkpointRig(t)
		r.chain.opStatus = "OPERATOR_STATUS_UNBONDING"
		if err := r.round(); err != nil || len(r.checkpoints()) != 0 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
	})
	t.Run("underfunded still checkpoints", func(t *testing.T) {
		r := checkpointRig(t)
		r.chain.opStatus = opUnderfunded
		if err := r.round(); err != nil || len(r.checkpoints()) != 1 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
	})
	t.Run("turned off", func(t *testing.T) {
		r := checkpointRig(t)
		r.w.cfg.CheckpointBlocks = 0
		if err := r.round(); err != nil || len(r.checkpoints()) != 0 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
	})
	t.Run("no pass yet", func(t *testing.T) {
		r := checkpointRig(t)
		if err := r.w.checkpoint(context.Background()); err != nil || len(r.checkpoints()) != 0 {
			t.Fatalf("err %v, sent %q", err, r.sentTypes())
		}
	})
}

// A wallet the metadata does not list is still a running worker: the
// checkpoint goes out with that wallet as its root.
func TestWorkerCheckpointsAnUnlistedWallet(t *testing.T) {
	r := checkpointRig(t)
	r.chain.opMeta = base64.StdEncoding.EncodeToString([]byte(`{"v":1,"backend":"arweave","wallets":[]}`))
	if err := r.round(); err != nil || len(r.checkpoints()) != 1 {
		t.Fatalf("err %v, sent %q", err, r.sentTypes())
	}
	if listsWallet("not base64", "x") || listsWallet(base64.StdEncoding.EncodeToString([]byte("{")), "x") {
		t.Fatal("unreadable metadata lists a wallet")
	}
}

// A checkpoint the chain refuses (a session key without the message) is an
// error that names the remedy, is retried after a while, and never stops
// the worker from storing.
func TestWorkerCheckpointRefused(t *testing.T) {
	r := checkpointRig(t)
	r.chain.failSend["*types.MsgSubmitCheckpoint"] = errors.New("msg type not allowed")
	err := r.round()
	if err == nil || !strings.Contains(err.Error(), "STW_CHECKPOINT_BLOCKS=0") {
		t.Fatalf("err %v", err)
	}
	r.chain.height = 501
	if err := r.round(); err != nil {
		t.Fatalf("retried on the next pass: %v", err)
	}
	delete(r.chain.failSend, "*types.MsgSubmitCheckpoint")
	r.chain.height = 500 + r.w.retryBlocks()
	if err := r.round(); err != nil || len(r.checkpoints()) != 1 {
		t.Fatalf("err %v, sent %q", err, r.sentTypes())
	}
}
