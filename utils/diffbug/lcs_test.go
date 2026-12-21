//go:build !386

package diffbug

import (
	"fmt"
	"math"
	"testing"
)

func reverse(s []string) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

func lcs(as, bs []string, a0, a1, b0, b1 int) []string {
	// 从顶部和底部跳过相等的元素
	hs, ts := []string{}, []string{}

	for a0 < a1 && b0 < b1 && as[a0] == bs[b0] {
		hs = append(hs, as[a0])
		a0++
		b0++
	}
	for a0 < a1 && b0 < b1 && as[a1-1] == bs[b1-1] {
		ts = append(ts, as[a1-1])
		a1--
		b1--
	}

	reverse(ts) // 反转 ts 切片以保持正确的顺序

	// 构建直方图，记录每个字符在两个字符串中的出现次数和位置
	hist := map[string]struct {
		ac, ai, bc, bi int
	}{}

	for i := a0; i < a1; i++ {
		if rec, exists := hist[as[i]]; exists {
			rec.ac++
			rec.ai = i
			hist[as[i]] = rec
		} else {
			hist[as[i]] = struct{ ac, ai, bc, bi int }{1, i, 0, -1}
		}
	}

	for i := b0; i < b1; i++ {
		if rec, exists := hist[bs[i]]; exists {
			rec.bc++
			rec.bi = i
			hist[bs[i]] = rec
		} else {
			hist[bs[i]] = struct{ ac, ai, bc, bi int }{0, -1, 1, i}
		}
	}

	// 找到在两个字符串中都出现且出现次数最少的字符
	cmp := math.MaxInt64
	var p string
	for k, rec := range hist {
		if rec.ac > 0 && rec.bc > 0 && rec.ac+rec.bc < cmp {
			p = k
			cmp = rec.ac + rec.bc
		}
	}

	// 如果没有这样的字符，则返回已经找到的相同子序列
	if p == "" {
		return append(hs, ts...)
	}

	rec := hist[p]
	// 递归地寻找左边和右边的最长公共子序列，并将它们与当前找到的字符合并
	left := lcs(as, bs, a0, rec.ai, b0, rec.bi)
	right := lcs(as, bs, rec.ai+1, a1, rec.bi+1, b1)

	return append(append(append(hs, left...), p), append(right, ts...)...)
}

func TestLcs(t *testing.T) {
	as := []string{"a", "b", "c", "d", "e"}
	bs := []string{"a", "c", "b", "d", "e"}
	result := lcs(as, bs, 0, len(as), 0, len(bs))
	fmt.Println(result)
}
