package store

import "testing"

func TestDecodeEmployeeLimit(t *testing.T) {
	for _, tc := range []struct {
		raw  []byte
		want int64
	}{
		{nil, 1_000_000},
		{[]byte("0"), 0},
		{[]byte("123456"), 123456},
		{[]byte("9007199254740991"), MaxEmployeeMonthlyLimit},
	} {
		got, err := decodeEmployeeLimit(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("decode %q = %d, %v, want %d", tc.raw, got, err, tc.want)
		}
	}
	for _, invalid := range []string{"", "null", "-1", "1.25", "true", `"100"`, "9007199254740992"} {
		if _, err := decodeEmployeeLimit([]byte(invalid)); err == nil {
			t.Fatalf("损坏的额度设置不能回退到默认值：%q", invalid)
		}
	}
}
