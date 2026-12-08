package zon

import (
	"bytes"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// integralFloatCases records what Zig 0.17.1's std.zon.parse does with float
// literals decoded into i64 and u8. A float literal goes into an integer type
// only when its value, held as f128, is exactly integral and in range.
// TestZigIntegralFloats re-checks every row against Zig.
var integralFloatCases = []struct {
	source string
	i64    *int64 // nil: Zig rejects the literal for i64
	u8     *uint8 // nil: Zig rejects the literal for u8
}{
	{"1.0", i64p(1), u8p(1)},
	{"1e3", i64p(1000), nil},
	{"-1.0", i64p(-1), nil},
	{"1.5", nil, nil},
	{"-0.0", i64p(0), u8p(0)},
	{"0x1p4", i64p(16), u8p(16)},
	{"0x1.8p1", i64p(3), u8p(3)},
	{"0x.1p4", i64p(1), u8p(1)},
	{"1_0.0e1", i64p(100), u8p(100)},
	{"255.0", i64p(255), u8p(255)},
	{"256.0", i64p(256), nil},
	{"1e19", nil, nil},
	{"9223372036854775807.0", i64p(9223372036854775807), nil},
	{"9223372036854775808.0", nil, nil},
	{"-9223372036854775808.0", i64p(-9223372036854775808), nil},
	// Beyond float64's 53-bit significand, but exact in f128.
	{"9007199254740993.0", i64p(9007199254740993), nil},
	{"9223372036854775295.0", i64p(9223372036854775295), nil},
	// Not integral once rounded to f128's 113-bit significand.
	{"1.00000000000000000001", nil, nil},
	{"12345678901234567890123.0e-3", nil, nil},
	{"1e-5", nil, nil},
	{"1e-400", nil, nil},
	{"1e400", nil, nil},
	{"100000000000000000000000.0", nil, nil},
}

func i64p(v int64) *int64 { return &v }
func u8p(v uint8) *uint8  { return &v }

func TestDecodeIntegralFloatsIntoIntegers(t *testing.T) {
	for _, tc := range integralFloatCases {
		var i int64
		err := Unmarshal([]byte(tc.source), &i)
		switch {
		case tc.i64 == nil && err == nil:
			t.Errorf("%s into int64 = %d; Zig rejects it", tc.source, i)
		case tc.i64 != nil && err != nil:
			t.Errorf("%s into int64: %v; Zig gives %d", tc.source, err, *tc.i64)
		case tc.i64 != nil && i != *tc.i64:
			t.Errorf("%s into int64 = %d; Zig gives %d", tc.source, i, *tc.i64)
		}
		var u uint8
		err = Unmarshal([]byte(tc.source), &u)
		switch {
		case tc.u8 == nil && err == nil:
			t.Errorf("%s into uint8 = %d; Zig rejects it", tc.source, u)
		case tc.u8 != nil && err != nil:
			t.Errorf("%s into uint8: %v; Zig gives %d", tc.source, err, *tc.u8)
		case tc.u8 != nil && u != *tc.u8:
			t.Errorf("%s into uint8 = %d; Zig gives %d", tc.source, u, *tc.u8)
		}
	}
	for _, s := range []string{"inf", "-inf", "nan"} {
		var i int64
		if err := Unmarshal([]byte(s), &i); err == nil {
			t.Errorf("%s into int64 = %d; want an error", s, i)
		}
	}
	// Into struct fields too, not only top-level values.
	var v struct{ N int }
	if err := Unmarshal([]byte(".{ .N = 2e2 }"), &v); err != nil || v.N != 200 {
		t.Errorf("struct field: %d, %v", v.N, err)
	}
	// Zig gives the same answers for i128 and u128 (checked with 0.17.1).
	for _, tc := range []struct{ source, want string }{
		{"1e30", "1000000000000000000000000000000"},
		{"-1e30", "-1000000000000000000000000000000"},
		{"1e38", "100000000000000000000000000000000000000"},
	} {
		var n big.Int
		if err := Unmarshal([]byte(tc.source), &n); err != nil || n.String() != tc.want {
			t.Errorf("%s into big.Int = %s, %v; want %s", tc.source, n.String(), err, tc.want)
		}
	}
	var n big.Int
	if err := Unmarshal([]byte("1.5"), &n); err == nil {
		t.Errorf("1.5 into big.Int = %s; want an error", n.String())
	}
}

// A short literal with a huge exponent must not build a huge integer only to
// find that it does not fit.
func TestDecodeHugeExponentIntoInteger(t *testing.T) {
	const src = "1e600000000"
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var i int64
	errInt := Unmarshal([]byte(src), &i)
	var n big.Int
	errBig := Unmarshal([]byte(src), &n)
	runtime.ReadMemStats(&after)
	if errInt == nil || errBig == nil {
		t.Errorf("%s decoded into an integer: %d, %v", src, i, &n)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 1<<20 {
		t.Errorf("decoding %s allocated %d bytes", src, got)
	}
}

// Opt in with ZON_TEST_ZIG=/path/to/zig. Checks integralFloatCases against
// Zig's own std.zon.parse.
func TestZigIntegralFloats(t *testing.T) {
	zig := os.Getenv("ZON_TEST_ZIG")
	if zig == "" {
		t.Skip("set ZON_TEST_ZIG to run the Zig reference parser")
	}
	var src bytes.Buffer
	src.WriteString(`const std = @import("std");
fn parse(T: type, s: [:0]const u8) ?T {
    var arena: std.heap.ArenaAllocator = .init(std.testing.allocator);
    defer arena.deinit();
    var diag: std.zon.parse.Diagnostics = undefined;
    return std.zon.parse.fromSlice(T, .{ .gpa = std.testing.allocator, .arena = arena.allocator(), .source = s, .diagnostics = &diag }) catch null;
}
`)
	want := func(p any) string {
		switch v := p.(type) {
		case *int64:
			if v != nil {
				return fmt.Sprint(*v)
			}
		case *uint8:
			if v != nil {
				return fmt.Sprint(*v)
			}
		}
		return "null"
	}
	for i, tc := range integralFloatCases {
		lit := strings.ReplaceAll(tc.source, `"`, `\"`)
		fmt.Fprintf(&src, "test \"case %d\" {\n    try std.testing.expectEqual(@as(?i64, %s), parse(i64, \"%s\"));\n    try std.testing.expectEqual(@as(?u8, %s), parse(u8, \"%s\"));\n}\n",
			i, want(tc.i64), lit, want(tc.u8), lit)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "integral_floats.zig")
	if err := os.WriteFile(path, src.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(os.TempDir(), "zon-zig-cache")
	out, err := exec.Command(zig, "test", path, "--cache-dir", cache, "--global-cache-dir", cache).CombinedOutput()
	if err != nil {
		t.Fatalf("Zig std.zon.parse disagrees: %v\n%s", err, out)
	}
}
