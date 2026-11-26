package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"

	servicetypes "sparkdream/x/service/types"
)

// A storage operator's work leaves a mark on the chain only when there is
// something to store: with no request, a worker that runs and one that has
// stopped look the same. So every CheckpointBlocks blocks the worker says
// that it is running, with the x/service message every operator type shares
// (MsgSubmitCheckpoint):
//
//   - height: the chain height a pass that ended without an error read the
//     requests at. Everything pending then was looked at.
//   - root: the address of the Arweave wallet the worker uploads from. It is
//     the sha256 of the wallet's public key, so its 32 bytes are the root as
//     they stand, and a reader can tell which wallet is at work and whether
//     the operator's metadata lists it.
//
// The checkpoint is a statement that the worker ran, not that it stored
// anything. The chain acts on a missing one only if governance gives the
// service type a checkpoint_max_lag_blocks.

const (
	opActive      = "OPERATOR_STATUS_ACTIVE"
	opUnderfunded = "OPERATOR_STATUS_UNDERFUNDED"
)

// checkpointing is what the worker remembers between passes about its
// checkpoints. None of it is saved: a restart reads the chain again.
type checkpointing struct {
	passHeight  int64  // height the last pass read the chain at
	serviceType string // the backend's x/service type, read by the pass
	known       bool   // last was read from the chain
	last        int64  // height of the operator's latest checkpoint, 0 if none
	notBefore   int64  // no attempt before this height
	note        string // the last reason for not checkpointing that was logged
}

// skips logs why no checkpoint is made, once per reason.
func (w *Worker) skips(reason string) {
	if w.cp.note != reason {
		w.cp.note = reason
		log.Printf("storageworker: checkpoint: waiting: %s", reason)
	}
}

// retryBlocks is how long the worker leaves the chain alone after a
// checkpoint that could not be made.
func (w *Worker) retryBlocks() int64 {
	return max(w.cfg.CheckpointBlocks/6, 10)
}

// walletRoot is the Arweave wallet's address as a checkpoint root.
func (w *Worker) walletRoot() ([]byte, error) {
	root, err := base64.RawURLEncoding.DecodeString(w.wallet.Address())
	if err != nil || len(root) != 32 {
		return nil, fmt.Errorf("the Arweave wallet address %q is not 32 bytes", w.wallet.Address())
	}
	return root, nil
}

// checkpoint tells the chain the worker is running, when one is due. Call
// it after a pass that ended without an error.
func (w *Worker) checkpoint(ctx context.Context) error {
	every := w.cfg.CheckpointBlocks
	height := w.cp.passHeight
	if every <= 0 || height <= 0 || w.cp.serviceType == "" || height < w.cp.notBefore {
		return nil
	}
	if !w.cp.known {
		last, err := w.lastCheckpoint(ctx)
		if err != nil {
			return fmt.Errorf("read checkpoint: %w", err)
		}
		w.cp.last, w.cp.known = last, true
	}
	if w.cp.last > 0 && height < w.cp.last+every {
		w.cp.notBefore = w.cp.last + every
		return nil
	}

	var out struct {
		Operator struct {
			Status   string `json:"status"`
			Metadata string `json:"metadata"`
		} `json:"operator"`
	}
	path := "/sparkdream/service/v1/operator/" + url.PathEscape(w.operator) + "/" + url.PathEscape(w.cp.serviceType)
	if err := w.chain.GetJSON(ctx, path, &out); err != nil {
		if !isNotFound(err) {
			return fmt.Errorf("read operator: %w", err)
		}
		w.skips(fmt.Sprintf("%s is not registered as a %s operator", w.operator, w.cp.serviceType))
		w.cp.notBefore = height + w.retryBlocks()
		return nil
	}
	// The chain takes a checkpoint only from an operator it tracks.
	if out.Operator.Status != opActive && out.Operator.Status != opUnderfunded {
		w.skips("the operator is " + out.Operator.Status)
		w.cp.notBefore = height + w.retryBlocks()
		return nil
	}
	root, err := w.walletRoot()
	if err != nil {
		return err
	}
	if !listsWallet(out.Operator.Metadata, w.wallet.Address()) {
		// Still a checkpoint: the worker is running. The mismatch is the
		// operator's to fix, and a reader sees it from the root.
		w.skips(fmt.Sprintf("note: the operator's metadata does not list the Arweave wallet %s", w.wallet.Address()))
	} else {
		w.cp.note = ""
	}

	msg := &servicetypes.MsgSubmitCheckpoint{Operator: w.operator, ServiceType: w.cp.serviceType, Height: height, Root: root}
	if err := w.send(ctx, msg); err != nil {
		w.cp.notBefore = height + w.retryBlocks()
		// The chain may hold a checkpoint this worker does not know of.
		w.cp.known = false
		return fmt.Errorf("submit checkpoint (a session key must cover MsgSubmitCheckpoint; STW_CHECKPOINT_BLOCKS=0 turns checkpoints off): %w", err)
	}
	w.cp.last, w.cp.notBefore = height, height+every
	log.Printf("storageworker: checkpoint: running at block %d, uploading from %s", height, w.wallet.Address())
	return nil
}

// lastCheckpoint is the height of the operator's latest checkpoint, 0 when
// it has made none.
func (w *Worker) lastCheckpoint(ctx context.Context) (int64, error) {
	var out struct {
		Checkpoint struct {
			Height num `json:"height"`
		} `json:"checkpoint"`
	}
	path := "/sparkdream/service/v1/checkpoint/" + url.PathEscape(w.operator) + "/" + url.PathEscape(w.cp.serviceType)
	if err := w.chain.GetJSON(ctx, path, &out); err != nil {
		if isNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	return int64(out.Checkpoint.Height), nil
}

// listsWallet reports whether operator metadata (base64 of
// {"v":1,"backend":...,"wallets":[...]}) names the wallet.
func listsWallet(metadataB64, wallet string) bool {
	raw, err := base64.StdEncoding.DecodeString(metadataB64)
	if err != nil {
		return false
	}
	var meta struct {
		Wallets []string `json:"wallets"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return false
	}
	for _, w := range meta.Wallets {
		if w == wallet {
			return true
		}
	}
	return false
}
