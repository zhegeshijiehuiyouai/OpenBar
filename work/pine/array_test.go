package pine

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"candle/lang"
)

const arrayScript = `//@version=6
indicator("x")
var array<float> last3 = array.new<float>()
last3.push(close)
if last3.size() > 3
    last3.shift()
float total = 0
for v in last3
    total += v
float w = 0
for [i, v] in last3
    w += i * v
int[] tmp = array.from(3, 1, 2)
array.sort(tmp, order.descending)
fresh = array.new_float(2, close)
plot(total, "sum3")
plot(array.indexof(last3, close), "pos")
plot(tmp.get(0) * 10 + tmp.last(), "sorted")
plot(fresh.sum(), "fresh")
plot(w, "weighted")
`

// Arrays keep what a var holds from bar to bar, and their functions,
// methods and loops see it.
func TestArrays(t *testing.T) {
	_, m := run(t, arrayScript, closes(1, 2, 3, 4, 5))
	checkPlot(t, m, 0, 1, 3, 6, 9, 12)
	checkPlot(t, m, 1, 0, 1, 2, 2, 2)
	checkPlot(t, m, 2, 31, 31, 31, 31, 31)
	checkPlot(t, m, 3, 2, 4, 6, 8, 10)
	checkPlot(t, m, 4, 0, 2, 8, 11, 14)
	if n := len(m.arrs.byID); n != 1 { // last3: the others were dropped as their bars ended
		t.Fatalf("%d arrays kept", n)
	}
}

// The newest bar, run again as it changes, starts from the arrays as they
// were before it: its pushes are not counted twice.
func TestArraysRunAgain(t *testing.T) {
	checkIncremental(t, "arrays", arrayScript)
}

// A call that gives nothing, last in an if, a switch or a function, runs:
// it was dropped as the block's value.
func TestVoidCallEndingABlock(t *testing.T) {
	_, m := run(t, `//@version=6
indicator("x")
var a = array.new_float()
add(v) =>
    a.push(v)
if close > 2
    a.push(close)
switch
    close > 3 => a.push(close)
add(0)
plot(a.size())
`, closes(1, 2, 3, 4))
	checkPlot(t, m, 0, 1, 2, 4, 7)
}

func TestArrayIndexOutOfRange(t *testing.T) {
	s, err := Compile("indicator(\"x\")\na = array.new_float(2)\nplot(a.get(5))")
	if err != nil {
		t.Fatal(err)
	}
	if m := s.Run(nil, closes(1), nil, 0, Env{}); m.Err == nil || !strings.Contains(m.Err.Error(), "超出范围") {
		t.Fatalf("error %v", m.Err)
	}
}

func TestArrayIndexOutOfBoundsClassification(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		index      float64
		size       int
		bounds     bool
	}{
		{"get", "a = array.new_float(2)\nplot(a.get(2))", 2, 2, true},
		{"set", "a = array.new_float(2)\na.set(2, 7)", 2, 2, true},
		{"negative get", "a = array.new_float(2)\nplot(a.get(-3))", -3, 2, true},
		{"negative set", "a = array.new_float(2)\na.set(-3, 7)", -3, 2, true},
		{"empty", "a = array.new_float()\nplot(a.get(0))", 0, 0, true},
		{"na index", "a = array.new_float(2)\nplot(a.get(na))", math.NaN(), 2, true},
		{"empty pop", "a = array.new_float()\nplot(a.pop())", -1, 0, true},
		{"invalid size", "a = array.new_float(-1)\nplot(a.size())", 0, 0, false},
		{"na array", "a = array.new_float(2)\na := na\nplot(a.get(0))", 0, 0, false},
		{"array limit", "a = array.new_float(100001)\nplot(a.size())", 0, 0, false},
		{"runtime error", "runtime.error(\"数组下标 2 超出范围（数组有 2 个元素）\")", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Compile("//@version=6\nindicator(\"x\")\n" + tc.body)
			if err != nil {
				t.Fatal(err)
			}
			m := s.Run(nil, closes(1), nil, 0, Env{})
			e, ok := m.Err.(*RunError)
			if !ok || e.ArrayIndexOutOfBounds != tc.bounds || e.Bar != 0 {
				t.Fatalf("error = %#v, want bounds=%v on bar 0", m.Err, tc.bounds)
			}
			if tc.bounds {
				want := lang.F("数组下标 %v 超出范围（数组有 %d 个元素）", tc.index, tc.size)
				if e.Msg != want || e.Error() != want {
					t.Fatalf("array error changed: %q, want %q", e.Msg, want)
				}
			}
		})
	}
}

func TestArrayNegativeIndicesKeepTheirBounds(t *testing.T) {
	_, m := run(t, `//@version=6
indicator("x")
a = array.from(3, 5)
plot(a.get(-2))
plot(a.get(-1))
a.set(-1, 7)
plot(a.get(1))
`, closes(1))
	checkPlot(t, m, 0, 3)
	checkPlot(t, m, 1, 5)
	checkPlot(t, m, 2, 7)
}

func TestArrayNegativeIndicesByVersion(t *testing.T) {
	for _, version := range []int{5, 6} {
		for _, tc := range []struct {
			name, body string
			want       float64
		}{
			{"get", "plot(a.get(-1))", 20},
			{"set", "a.set(-1, 30)\nplot(a.get(1))", 30},
			{"insert", "a.insert(-1, 30)\nplot(a.get(1))", 30},
			{"remove", "plot(a.remove(-1))", 20},
		} {
			t.Run(fmt.Sprintf("v%d/%s", version, tc.name), func(t *testing.T) {
				s, err := Compile(fmt.Sprintf("//@version=%d\nindicator(\"Array boundary\")\na = array.from(10, 20)\n%s", version, tc.body))
				if err != nil {
					t.Fatal(err)
				}
				m := s.Run(nil, closes(1), nil, 0, Env{})
				if version == 5 {
					e, ok := m.Err.(*RunError)
					if !ok || !e.ArrayIndexOutOfBounds || e.Msg != lang.F("数组下标 %v 超出范围（数组有 %d 个元素）", -1.0, 2) {
						t.Fatalf("v5 negative index error = %#v", m.Err)
					}
					return
				}
				if m.Err != nil {
					t.Fatal(m.Err)
				}
				checkPlot(t, m, 0, tc.want)
			})
		}
	}
}

func TestArrayLastAndPopInVersion5(t *testing.T) {
	_, m := run(t, `//@version=5
indicator("Array tail")
a = array.from(10, 20)
plot(a.last())
plot(a.pop())
plot(a.last())
`, closes(1))
	checkPlot(t, m, 0, 20)
	checkPlot(t, m, 1, 20)
	checkPlot(t, m, 2, 10)
}

// On a sorted array, binary_search finds a value or gives -1; leftmost and
// rightmost give the elements either side of where a missing one would be.
func TestBinarySearch(t *testing.T) {
	_, m := run(t, `//@version=5
indicator("x")
a = array.from(1, 3, 3, 5)
plot(a.binary_search(3))
plot(a.binary_search(4))
plot(a.binary_search_leftmost(4))
plot(a.binary_search_rightmost(4))
plot(a.binary_search_leftmost(3))
plot(a.binary_search_rightmost(3))
`, closes(1))
	for j, w := range []float64{1, -1, 2, 3, 1, 2} {
		checkPlot(t, m, j, w)
	}
}

func TestArrayNegativeIndicesRemainOutOfBounds(t *testing.T) {
	for _, version := range []int{5, 6} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			sc, err := Compile(fmt.Sprintf("//@version=%d\nindicator(\"Array boundary\")\na=array.from(10,20)\nplot(a.get(-3))", version))
			if err != nil {
				t.Fatal(err)
			}
			vm := sc.Run(nil, closes(1), nil, 0, Env{})
			e, ok := vm.Err.(*RunError)
			if !ok || e.Msg != lang.F("数组下标 %v 超出范围（数组有 %d 个元素）", -3.0, 2) {
				t.Fatalf("out-of-bounds index error=%#v", vm.Err)
			}
		})
	}
}
