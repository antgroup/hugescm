package object

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/emirpasic/gods/trees/binaryheap"

	"github.com/antgroup/hugescm/modules/plumbing"
)

func TestSignature(t *testing.T) {
	s := "ZETA <zeta@alipay.com> 1706262944 +0800"
	var signature Signature
	signature.Decode([]byte(s))
	fmt.Fprintf(os.Stderr, "%v\n", signature)
}

func TestBinaryHeap(t *testing.T) {
	numbers := []int{1, 2, 3, 5, 6, 128, 8, 4, 7}
	p := binaryheap.NewWithIntComparator()
	for _, i := range numbers {
		p.Push(i)
	}
	for {
		v, ok := p.Pop()
		if !ok {
			break
		}
		fmt.Fprintf(os.Stderr, "%v\n", v)
	}
}

// TestCommitDecodeWithMultipleParents tests decoding a commit with multiple parents
func TestCommitDecodeWithMultipleParents(t *testing.T) {
	input := `tree e8ad84c41c2acde27c77fa212b8865cd3acfe6fb
parent a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2
parent b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3
parent c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4
author Pat Doe <pdoe@example.org> 1337892984 -0700
committer Pat Doe <pdoe@example.org> 1337892984 -0700

test message`

	// Create a reader that implements the Reader interface
	r := strings.NewReader(input)
	reader := &testReader{
		Reader:  r,
		hash:    plumbing.NewHash("test"),
		objType: CommitObject,
	}

	commit := new(Commit)
	err := commit.Decode(reader)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if len(commit.Parents) != 3 {
		t.Errorf("Expected 3 parents, got %d", len(commit.Parents))
	}
}

// TestCommitDecodeWithSpecialCharacters tests decoding a commit with special characters
func TestCommitDecodeWithSpecialCharacters(t *testing.T) {
	input := `tree e8ad84c41c2acde27c77fa212b8865cd3acfe6fb
author 张三 <zhangsan@example.com> 1337892984 +0800
committer 张三 <zhangsan@example.com> 1337892984 +0800
custom value with spaces & special!@#$%^&*()_+-=[]{}|;':",./<>?

test message with 中文 and 日本語`

	// Create a reader that implements the Reader interface
	r := strings.NewReader(input)
	reader := &testReader{
		Reader:  r,
		hash:    plumbing.NewHash("test"),
		objType: CommitObject,
	}

	commit := new(Commit)
	err := commit.Decode(reader)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if !strings.Contains(commit.Author.String(), "张三") {
		t.Error("Expected author to contain 张三")
	}
	if len(commit.ExtraHeaders) != 1 {
		t.Errorf("Expected 1 extra header, got %d", len(commit.ExtraHeaders))
	}
	if commit.ExtraHeaders[0].K != "custom" {
		t.Errorf("Expected key 'custom', got %s", commit.ExtraHeaders[0].K)
	}
	if commit.ExtraHeaders[0].V != "value with spaces & special!@#$%^&*()_+-=[]{}|;':\",./<>?" {
		t.Errorf("Unexpected extra header value")
	}
	if !strings.Contains(commit.Message, "中文") {
		t.Error("Expected message to contain 中文")
	}
	if !strings.Contains(commit.Message, "日本語") {
		t.Error("Expected message to contain 日本語")
	}
}

// TestCommitDecodeWithExtraHeaderBeforeStandard tests decoding a commit with extra header before standard headers
func TestCommitDecodeWithExtraHeaderBeforeStandard(t *testing.T) {
	input := `tree e8ad84c41c2acde27c77fa212b8865cd3acfe6fb
custom extra header before standard
author Pat Doe <pdoe@example.org> 1337892984 -0700
committer Pat Doe <pdoe@example.org> 1337892984 -0700

test message`

	// Create a reader that implements the Reader interface
	r := strings.NewReader(input)
	reader := &testReader{
		Reader:  r,
		hash:    plumbing.NewHash("test"),
		objType: CommitObject,
	}

	commit := new(Commit)
	err := commit.Decode(reader)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if len(commit.ExtraHeaders) != 1 {
		t.Errorf("Expected 1 extra header, got %d", len(commit.ExtraHeaders))
	}
	if commit.ExtraHeaders[0].K != "custom" {
		t.Errorf("Expected key 'custom', got %s", commit.ExtraHeaders[0].K)
	}
	if commit.ExtraHeaders[0].V != "extra header before standard" {
		t.Errorf("Expected 'extra header before standard', got %s", commit.ExtraHeaders[0].V)
	}
}

// TestCommitDecodeWithComplexHeaders tests decoding a commit with complex multi-line headers
func TestCommitDecodeWithComplexHeaders(t *testing.T) {
	input := `tree e8ad84c41c2acde27c77fa212b8865cd3acfe6fb
parent b343c8beec664ef6f0e9964d3001c7c7966331ae
author Pat Doe <pdoe@example.org> 1337892984 -0700
committer Pat Doe <pdoe@example.org> 1337892984 -0700
mergetag object 1e8a52e18cfb381bc9cc1f0b720540364d2a6edd
 type commit
 tag random
 tagger J. Roe <jroe@example.ca> 1337889148 -0600

Random changes`

	// Create a reader that implements the Reader interface
	r := strings.NewReader(input)
	reader := &testReader{
		Reader:  r,
		hash:    plumbing.NewHash("test"),
		objType: CommitObject,
	}

	commit := new(Commit)
	err := commit.Decode(reader)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}

	// Verify ExtraHeaders
	if len(commit.ExtraHeaders) != 1 {
		t.Errorf("Expected 1 extra header, got %d", len(commit.ExtraHeaders))
	}
	if commit.ExtraHeaders[0].K != "mergetag" {
		t.Errorf("Expected key 'mergetag', got %s", commit.ExtraHeaders[0].K)
	}
	if !strings.Contains(commit.ExtraHeaders[0].V, "object 1e8a52e18cfb381bc9cc1f0b720540364d2a6edd") {
		t.Error("Expected extra header to contain 'object 1e8a52e18cfb381bc9cc1f0b720540364d2a6edd'")
	}
	if !strings.Contains(commit.ExtraHeaders[0].V, "type commit") {
		t.Error("Expected extra header to contain 'type commit'")
	}
	if !strings.Contains(commit.ExtraHeaders[0].V, "tag random") {
		t.Error("Expected extra header to contain 'tag random'")
	}
	if !strings.Contains(commit.ExtraHeaders[0].V, "tagger J. Roe <jroe@example.ca> 1337889148 -0600") {
		t.Error("Expected extra header to contain 'tagger J. Roe <jroe@example.ca> 1337889148 -0600'")
	}
}

// testReader implements the Reader interface for testing purposes
type testReader struct {
	io.Reader
	hash    plumbing.Hash
	objType ObjectType
}

func (r *testReader) Hash() plumbing.Hash {
	return r.hash
}

func (r *testReader) Type() ObjectType {
	return r.objType
}
