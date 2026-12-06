package types

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// MaxContentRefLength bounds a content reference: two short names and at
// most two decimal uint64 ids.
const MaxContentRefLength = 96

// ContentRef names one piece of on-chain content by the module that owns
// it, its kind and its numeric ids: "blog/post/42", "rep/initiative/5",
// "artifact/token/3/17". It is the one spelling modules use to point at each
// other's content (x/season nominations, x/forum discussion subjects).
//
// A reference is canonical: lower-case names, decimal ids without sign or
// leading zeros, so one piece of content has exactly one reference and
// duplicate checks cannot be dodged with "blog/post/01".
type ContentRef struct {
	Module string
	Kind   string
	IDs    []uint64
}

// ParseCanonicalID parses a decimal id and rejects any spelling other than
// the canonical one (leading zeros, signs, spaces).
func ParseCanonicalID(s string) (uint64, bool) {
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil || strconv.FormatUint(id, 10) != s {
		return 0, false
	}
	return id, true
}

// ParseContentRef parses "module/kind/id[/id...]" with numeric ids. It
// checks the spelling only; whether the module and kind exist, how many ids
// the kind takes and whether the content is there is the caller's business.
func ParseContentRef(ref string) (ContentRef, error) {
	if len(ref) > MaxContentRefLength {
		return ContentRef{}, fmt.Errorf("reference longer than %d bytes", MaxContentRefLength)
	}
	parts := strings.Split(ref, "/")
	if len(parts) < 3 {
		return ContentRef{}, fmt.Errorf("expected module/kind/id, got %q", ref)
	}
	if !isRefName(parts[0]) || !isRefName(parts[1]) {
		return ContentRef{}, fmt.Errorf("module and kind must be lower-case names, got %q", ref)
	}
	out := ContentRef{Module: parts[0], Kind: parts[1], IDs: make([]uint64, 0, len(parts)-2)}
	for _, p := range parts[2:] {
		id, ok := ParseCanonicalID(p)
		if !ok {
			return ContentRef{}, fmt.Errorf("invalid id %q in %q", p, ref)
		}
		out.IDs = append(out.IDs, id)
	}
	return out, nil
}

// KindKey is "module/kind", the part of the reference that names what sort
// of content it is.
func (r ContentRef) KindKey() string {
	return r.Module + "/" + r.Kind
}

// String is the canonical spelling ParseContentRef accepts.
func (r ContentRef) String() string {
	var b strings.Builder
	b.WriteString(r.Module)
	b.WriteByte('/')
	b.WriteString(r.Kind)
	for _, id := range r.IDs {
		b.WriteByte('/')
		b.WriteString(strconv.FormatUint(id, 10))
	}
	return b.String()
}

func isRefName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// ContentSource answers, for one kind of content reference, whether the
// content exists and is shown to everyone. The module that owns the content
// answers; the module that holds the reference asks (x/collect on-chain
// items, x/forum discussion subjects). It runs inside transactions: one or
// two reads by key, never a scan.
type ContentSource interface {
	// IDCount is how many ids a reference of this kind takes. The asking
	// module refuses any other count before it calls ContentVisible.
	IDCount() int
	ContentVisible(ctx context.Context, ids []uint64) bool
}
