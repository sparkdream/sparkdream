package arweave

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What Submit makes of a node's answers: a transaction the node already has
// is posted, in whatever words and with whatever status the node says so; a
// refusal is ErrRefused; anything else may pass and is neither.
func TestSubmitAnswers(t *testing.T) {
	w := wallet(t)
	tx, err := NewDataTx([]byte("x"), nil, b64.EncodeToString(make([]byte, 48)), "1")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Sign(tx); err != nil {
		t.Fatal(err)
	}
	status, body := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(status)
		_, _ = rw.Write([]byte(body))
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	for _, tc := range []struct {
		status  int
		body    string
		ok      bool
		refused bool
	}{
		{200, "OK", true, false},
		{208, "Transaction already processed.", true, false},
		{400, "Transaction already processed.", true, false},
		{400, "Transaction is already on the weave.", true, false},
		{400, "Transaction is already in the mempool.", true, false},
		{400, "Invalid anchor (last_tx).", false, true},
		{413, "<html>Request Entity Too Large</html>", false, true},
		{503, "busy", false, false},
		{429, "Too Many Requests", false, false},
	} {
		status, body = tc.status, tc.body
		err := c.Submit(context.Background(), tx)
		if (err == nil) != tc.ok || errors.Is(err, ErrRefused) != tc.refused {
			t.Errorf("status %d %q: err = %v", tc.status, tc.body, err)
		}
	}
}

func TestTransferTx(t *testing.T) {
	w := wallet(t)
	to := strings.Repeat("T", 43)
	anchor := b64.EncodeToString(make([]byte, 48))
	tx, err := NewTransferTx(to, "1000000000000", anchor, "5000")
	if err != nil {
		t.Fatal(err)
	}
	if tx.Target != to || tx.Quantity != "1000000000000" || tx.DataSize != "0" || tx.DataRoot != "" || tx.Data != "" {
		t.Fatalf("transfer %+v", tx)
	}
	if err := w.Sign(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Verify(); err != nil {
		t.Fatal(err)
	}
	// The signature covers the target and the amount.
	moved := *tx
	moved.Target = strings.Repeat("U", 43)
	if moved.Verify() == nil {
		t.Fatal("a changed target verifies")
	}
	more := *tx
	more.Quantity = "2000000000000"
	if more.Verify() == nil {
		t.Fatal("a changed amount verifies")
	}
	for _, q := range []string{"", "0", "-5", "1.5", "abc", "+7"} {
		if _, err := NewTransferTx(to, q, anchor, "5000"); err == nil {
			t.Fatalf("quantity %q accepted", q)
		}
	}
	if _, err := NewTransferTx("not an address", "5", anchor, "5000"); err == nil {
		t.Fatal("a malformed target accepted")
	}
}
