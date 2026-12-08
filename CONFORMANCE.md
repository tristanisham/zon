# ZON conformance

Validated on 2026-10-24 against Zig 0.17.0. The reference is Zig's
[ZON front end](https://github.com/ziglang/zig/blob/0.17.0/lib/std/zig/ZonGen.zig),
[tokenizer](https://github.com/ziglang/zig/blob/0.17.0/lib/std/zig/tokenizer.zig),
[number literals](https://github.com/ziglang/zig/blob/0.17.0/lib/std/zig/number_literal.zig),
[string literals](https://github.com/ziglang/zig/blob/0.17.0/lib/std/zig/string_literal.zig),
and [runtime parser](https://github.com/ziglang/zig/blob/0.17.0/lib/std/zon/parse.zig).

`reference_test.go` preserves 655 cases from the earlier Delta work in
`testdata/zig-conformance.tsv`. The default Go suite compares both acceptance and
canonical values against these recorded Zig results. With `ZON_TEST_ZIG` set,
the suite builds `testdata/oracle/oracle.zig` and revalidates 654 recorded results
against the installed reference compiler. One malformed character literal
(`'` followed by a truncated UTF-8 byte and `'`) panics in Zig 0.17.0; its
reference result is explicitly skipped, while Go rejects it normally.

`conformance_test.go` adds focused regression cases, checks the exported decode
and encode behavior, and submits fresh encoder output to Zig. Those cases also
seed the existing Go fuzzers.

`differential_test.go` generates random documents near the edges of the
grammar, mutates about half of them at the token and byte level, and checks
that the library and Zig's front end agree on every one: the same accept or
reject verdict and the same value. It also marshals random Go values and checks
that Zig reads back what the library does. It runs only with `ZON_TEST_ZIG`
set. On 2026-12-08, 500,000 documents (seed 21) and 50,000 marshaled values
showed no mismatches against Zig 0.17.0 or 0.17.1.

`integral_float_test.go` records how Zig's `std.zon.parse` decodes float
literals into integer types; with `ZON_TEST_ZIG` set, it checks each recorded
result against Zig.

## Reproduce

```bash
go test ./...
ZON_TEST_ZIG=/absolute/path/to/zig go test . \
  -run 'TestConformance|TestReferenceCorpus|TestZigConformance|TestEncoderRejectsDuplicateTags|TestZigIntegralFloats' \
  -count=1 -v
ZON_TEST_ZIG=/absolute/path/to/zig go test . -run 'TestDifferential' \
  -zon.diff.n=500000 -zon.diff.seed=21 -count=1 -v
go test -race ./...
go vet ./...
go test . -run '^$' -fuzz '^FuzzUnmarshalNoPanic$' -fuzztime=15s -parallel=4
go test . -run '^$' -fuzz '^FuzzMarshalUnmarshalRoundTrip$' -fuzztime=15s -parallel=4
```

The optional reference tests target Zig 0.17.0's APIs. They do not download or
switch the user's Zig installation. Normal library and CLI builds require Go
only.

## Corrections

- Reject duplicate fields, including names duplicated through escapes.
- Distinguish bare keywords, quoted identifiers, and scalar literals; quote
  reserved keywords when encoding names. Reject empty and NUL-containing names,
  and duplicate struct tags that would emit duplicate fields.
- Validate all numeric syntax before decoding, including ignored fields.
  Reject uppercase base prefixes, misplaced separators, leading decimal zeros,
  negative integer zero, and negated character literals.
- Support whitespace/comments between `.` and `{`, an initial UTF-8 BOM, hex
  floats without an explicit exponent, and `1.e5`/`0x1.p0` spellings.
- Reject out-of-range Unicode escapes, surrogate string escapes, raw control
  bytes, and documentation comments. Preserve byte escapes and non-UTF-8 strings.
- Join multiline string tokens across whitespace and ordinary comments;
  normalize CRLF line endings. Escape DEL when encoding strings.
- Decode exactly integral float literals (`1.0`, `1e3`, `0x1p4`) into integer
  destinations, as `std.zon.parse` does. The value is taken at f128 precision,
  so `9007199254740993.0` decodes exactly into an `int64`. A literal whose
  magnitude cannot fit is rejected before any large integer is built.
- Preserve integers beyond 64 bits using `*big.Int` during generic decoding and
  support encoding `big.Int` and `*big.Int`. Convert integer literals in any base
  to Go floats. Narrow overflowing float literals to infinity, matching Zig.

## Known differences

- Zig 0.17's front end accepts a hex float with no digits at all, only an
  exponent, such as `0x.p64`, and reads it as zero, although Zig's grammar and
  `std.fmt.parseFloat` reject it. The library rejects it. Spellings with a
  fraction digit, such as `0x.8` or `0x.0`, are accepted by both.

## Go API boundaries

Syntax acceptance is separate from conversion to a Go destination. A valid ZON
value can fail to fit the requested Go type. Integer destinations accept integer
and character literals, and float literals whose value is exactly integral and
in range, as Zig's typed runtime decoder does; `1.5`, `1e-5`, `inf` and `nan`
are errors there. `big.Int` destinations accept integral float literals up to
65535 bits, the width of Zig's widest integer type. Float destinations accept
integer and float literals. Generic decoding into `any` keeps float literals as
`float64`.

Generic floats use IEEE float64. Zig's front end parses via f128; double
rounding and known Zig float-parser differences can produce different low bits.
For these recorded cases the suite explicitly accepts Zig's direct f64 result
as well as its f128-to-f64 result. This is not a claim of f128 precision.

An empty `.{}` decodes generically as `[]any{}` because it does not identify an
object or an array. The package accepts it into explicitly typed structs, maps,
slices, and arrays. Unknown Go struct fields are ignored, but their ZON syntax
is still checked. Comments and source formatting are not preserved. Custom
`MarshalZON` implementations remain responsible for returning valid ZON.
