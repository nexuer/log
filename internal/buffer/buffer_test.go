// Copyright 2022 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package buffer

import (
	"fmt"
	"testing"
)

func Test(t *testing.T) {
	b := New()
	defer b.Free()
	b.WriteString("hello")
	b.WriteByte(',')
	b.Write([]byte(" world"))
	fmt.Println(b.Len(), b.Cap())
	b.SetCap(b.Len())
	fmt.Println(b.Len(), b.Cap())
	got := b.String()
	want := "hello, world"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if string(b.Bytes()) != want {
		t.Errorf("Bytes() = %q, want %q", string(b.Bytes()), want)
	}
	b.SetLen(5)
	if b.String() != "hello" {
		t.Errorf("after SetLen(5): %q", b.String())
	}
	b.Reset()
	if b.Len() != 0 {
		t.Errorf("after Reset(): len=%d, want 0", b.Len())
	}
}
