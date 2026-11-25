package arweave

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
)

// NewTransferTx builds an unsigned transaction that moves quantity winston
// to an address and stores no data. anchor is a recent block hash
// (Client.Anchor) and reward the fee (Client.TransferPrice).
func NewTransferTx(target, quantity, anchor, reward string) (*Transaction, error) {
	if !ValidID(target) {
		return nil, errors.New("arweave: the target is not an address")
	}
	q, ok := new(big.Int).SetString(quantity, 10)
	if !ok || q.Sign() <= 0 || !digitsRe.MatchString(quantity) {
		return nil, fmt.Errorf("arweave: quantity %q is not a positive number of winston", quantity)
	}
	return &Transaction{
		Format:   2,
		LastTx:   anchor,
		Tags:     []Tag{},
		Target:   target,
		Quantity: q.String(),
		Data:     "",
		DataSize: "0",
		DataRoot: "",
		Reward:   reward,
	}, nil
}

// TransferPrice returns the fee, in winston, of a transfer to an address.
// It depends on the address: a first transfer to a wallet costs more.
func (c *Client) TransferPrice(ctx context.Context, target string) (string, error) {
	if !ValidID(target) {
		return "", errors.New("arweave: the target is not an address")
	}
	status, body, err := c.do(ctx, http.MethodGet, "/price/0/"+target, nil)
	if err != nil {
		return "", err
	}
	price := strings.TrimSpace(string(body))
	if status != http.StatusOK || !digitsRe.MatchString(price) {
		return "", fmt.Errorf("arweave: price: status %d", status)
	}
	return price, nil
}
