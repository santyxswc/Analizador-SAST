/*
 * @file lower_test.go
 * @brief Tests of the lowering: golden IR dumps for each group of PHP constructs, name resolution, and the limits
 * that keep hostile input from exhausting the stack or duplicating code without bound.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/app"
	"github.com/santyxswc/sink-php/internal/ir"
)

var update = flag.Bool("update", false, "rewrite the golden .ir files from the current output")

const irDir = "../../../testdata/ir"

// lower parses and lowers src, and fails the test if any function breaks an
// IR invariant.
func lower(t testing.TB, w app.Worker, src string) *ir.File {
	t.Helper()
	res, err := w.Analyze(context.Background(), "test.php", []byte(src))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	verify(t, res.IR)
	return res.IR
}

func verify(t testing.TB, file *ir.File) {
	t.Helper()
	if file == nil {
		t.Fatal("no IR")
	}
	for _, fn := range file.Functions {
		if err := fn.Verify(); err != nil {
			t.Fatalf("invalid IR:\n%v\n%s", err, fn)
		}
	}
}

// TestGoldenIR compares the printed IR of every testdata/ir/*.php file with
// the .ir file next to it. Run "go test ./internal/adapters/phpfrontend
// -run TestGoldenIR -update" after an intended change, and review the diff.
func TestGoldenIR(t *testing.T) {
	sources, err := filepath.Glob(filepath.Join(irDir, "*.php"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) == 0 {
		t.Fatal("no IR test cases found")
	}
	w := newWorker(t)
	for _, source := range sources {
		name := strings.TrimSuffix(filepath.Base(source), ".php")
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			file := lower(t, w, string(src))
			var got bytes.Buffer
			if err := file.WriteText(&got); err != nil {
				t.Fatal(err)
			}

			golden := strings.TrimSuffix(source, ".php") + ".ir"
			if *update {
				if err := os.WriteFile(golden, got.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("IR differs from %s\n--- got ---\n%s\n--- want ---\n%s", golden, got.String(), want)
			}
		})
	}
}

// irOf lowers a snippet and returns the printed body of one function.
func irOf(t *testing.T, src string, function int) string {
	t.Helper()
	file := lower(t, newWorker(t), "<?php\n"+src)
	if function >= len(file.Functions) {
		t.Fatalf("only %d functions", len(file.Functions))
	}
	return file.Functions[function].String()
}

func TestNameResolution(t *testing.T) {
	src := `
namespace App\Http;
use App\Models\User;
use App\Support\Arr as A;
use App\Support\{Str, Num as N};
use function App\Support\clean;
use function App\Support\{first, last as tail};

f();
clean();
first();
tail();
\g();
Sub\h();
namespace\i();
new User();
new A();
new Str();
new N();
new Local();
new \Root();
new A\Inner();
Local::CONSTANT;
User::class;
$x instanceof Local;
try { } catch (Missing | \Top $e) { }
`
	got := irOf(t, src, 0)
	for _, want := range []string{
		"call f()",
		"call App\\Support\\clean()",
		"call App\\Support\\first()",
		"call App\\Support\\last()",
		"call g()",
		"call App\\Http\\Sub\\h()",
		"call App\\Http\\i()",
		"new App\\Models\\User()",
		"new App\\Support\\Arr()",
		"new App\\Support\\Str()",
		"new App\\Support\\Num()",
		"new App\\Http\\Local()",
		"new Root()",
		"new App\\Support\\Arr\\Inner()",
		"$x instanceof App\\Http\\Local",
		"catch App\\Http\\Missing|Top",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("IR lacks %q:\n%s", want, got)
		}
	}
}

func TestUnqualifiedFunctionKeepsBothCandidates(t *testing.T) {
	file := lower(t, newWorker(t), "<?php namespace App; strlen($s);")
	var call *ir.Call
	for _, in := range file.Functions[0].Blocks[0].Instrs {
		if in.Op == ir.OpCall {
			call = in.Call
		}
	}
	if call == nil || call.Name != "strlen" || call.NSName != `App\strlen` {
		t.Errorf("got %+v, want the global name and the namespaced candidate", call)
	}
}

func TestBracedNamespacesResetImports(t *testing.T) {
	src := `
namespace A { use X\Thing; new Thing(); }
namespace B { new Thing(); }
namespace { new Thing(); }
`
	got := irOf(t, src, 0)
	for _, want := range []string{`new X\Thing()`, `new B\Thing()`, "new Thing()"} {
		if !strings.Contains(got, want) {
			t.Errorf("IR lacks %q:\n%s", want, got)
		}
	}
}

func TestSelfParentAndStatic(t *testing.T) {
	src := `
namespace App;
class Child extends Base {
    function m() { self::a(); parent::b(); static::c(); return new self(); }
}
`
	got := irOf(t, src, 1)
	for _, want := range []string{`call App\Child::a()`, `call App\Base::b()`, `call App\Child::c()`, `new App\Child()`} {
		if !strings.Contains(got, want) {
			t.Errorf("IR lacks %q:\n%s", want, got)
		}
	}
}

func TestClassMetadata(t *testing.T) {
	src := `<?php
namespace App;
abstract class Shape extends Base implements HasArea, \Countable {
    use Loggable;
    public static $count;
    private $name, $tags;
    function area() {}
    abstract function edges();
}
interface HasArea extends A, B {}
`
	file := lower(t, newWorker(t), src)
	if len(file.Classes) != 2 {
		t.Fatalf("got %d classes, want 2", len(file.Classes))
	}
	shape := file.Classes[0]
	if shape.Name != `App\Shape` || shape.Parent != `App\Base` ||
		strings.Join(shape.Interfaces, ",") != `App\HasArea,Countable` ||
		strings.Join(shape.Traits, ",") != `App\Loggable` || len(shape.Methods) != 2 || len(shape.Props) != 3 {
		t.Errorf("unexpected class data: %+v", shape)
	}
	if !shape.Props[0].Static || shape.Props[1].Static {
		t.Errorf("unexpected properties: %+v", shape.Props)
	}
	if !file.Functions[shape.Methods[1]].Abstract {
		t.Error("the abstract method must have no body")
	}
	if got := strings.Join(file.Classes[1].Interfaces, ","); got != `App\A,App\B` {
		t.Errorf("interface parents = %q", got)
	}
}

func TestSyntaxErrorsBecomeOpaqueInstructions(t *testing.T) {
	file := lower(t, newWorker(t), "<?php\n$a = $_GET['a'];\nfunction broken( {\n$b = $a;\n")
	opaque := 0
	for _, fn := range file.Functions {
		opaque += fn.Opaque
	}
	if opaque == 0 {
		t.Errorf("code the parser rejected must be recorded as opaque:\n%s", file.Functions[0])
	}
	if !strings.Contains(file.Functions[0].String(), `$a = $_GET["a"]`) {
		t.Errorf("code before the error must lower normally:\n%s", file.Functions[0])
	}
}

func TestShortEchoWithSeveralOperandsIsRecovered(t *testing.T) {
	// The grammar rejects "<?= $a, $b ?>"; the first operand must still
	// reach an echo.
	got := irOf(t, `?><p><?= $_GET['a'], $x ?></p>`, 0)
	if !strings.Contains(got, `echo($_GET["a"]`) {
		t.Errorf("no echo recovered:\n%s", got)
	}
}

func TestDeepNestingIsBounded(t *testing.T) {
	w := newWorker(t)
	for name, src := range map[string]string{
		"parentheses": "<?php $x = " + strings.Repeat("(", 5000) + "$a" + strings.Repeat(")", 5000) + ";",
		"arrays":      "<?php $x = " + strings.Repeat("[", 5000) + "$a" + strings.Repeat("]", 5000) + ";",
		"blocks":      "<?php " + strings.Repeat("if ($a) {", 3000) + "echo $b;" + strings.Repeat("}", 3000),
		"else-if":     "<?php if ($a) {}" + strings.Repeat(" else if ($a) {}", 3000),
		"ternaries":   "<?php $x = " + strings.Repeat("$a ? $b : ", 3000) + "$c;",
		"calls":       "<?php " + strings.Repeat("f(", 5000) + "$a" + strings.Repeat(")", 5000) + ";",
	} {
		t.Run(name, func(t *testing.T) {
			file := lower(t, w, src)
			opaque := 0
			for _, fn := range file.Functions {
				opaque += fn.Opaque
			}
			if opaque == 0 {
				t.Error("code beyond the depth limit must be recorded as opaque")
			}
		})
	}
}

func TestLongConcatenationIsNotDeep(t *testing.T) {
	// A chain of 20,000 operands leans left in the tree; it must lower to
	// one instruction without recursion and without hitting the limit.
	src := "<?php $x = $a" + strings.Repeat(" . $a", 20_000) + ";"
	file := lower(t, newWorker(t), src)
	fn := file.Functions[0]
	if fn.Opaque != 0 {
		t.Fatalf("a long concatenation must not be opaque")
	}
	if got := len(fn.Blocks[0].Instrs[0].Args); got != 20_001 {
		t.Errorf("concat has %d operands, want 20001", got)
	}
}

func TestFinallyDuplicationIsBounded(t *testing.T) {
	// Each level lowers its finally body once per way out, so nesting
	// multiplies the copies. The budget must stop it.
	src := "<?php function f() {" + strings.Repeat("try { g(); } finally {", 40) + "h();" + strings.Repeat("}", 40) + "}"
	file := lower(t, newWorker(t), src)
	instrs := 0
	for _, blk := range file.Functions[1].Blocks {
		instrs += len(blk.Instrs)
	}
	if instrs > 20*maxFinallyCopies {
		t.Errorf("%d instructions: finally bodies were duplicated without bound", instrs)
	}
	if file.Functions[1].Opaque == 0 {
		t.Error("copies beyond the budget must be recorded as opaque")
	}
}

func TestClosureInsideFinallyIsDeclaredOnce(t *testing.T) {
	src := "<?php function f() { try { g(); } finally { $c = function () { return 1; }; } }"
	file := lower(t, newWorker(t), src)
	closures := 0
	for _, fn := range file.Functions {
		if fn.Kind == ir.FuncClosure {
			closures++
		}
	}
	if closures != 1 {
		t.Errorf("got %d closures, want 1", closures)
	}
}

func TestSpansPointAtTheSource(t *testing.T) {
	file := lower(t, newWorker(t), "<?php\n\n  $ñ = foo($a,\n    $b);\n")
	in := file.Functions[0].Blocks[0].Instrs[0]
	if in.Op != ir.OpCall {
		t.Fatalf("unexpected first instruction: %s", in)
	}
	want := ir.Span{}
	want.Start.Line, want.Start.Column = 3, 8
	want.End.Line, want.End.Column = 4, 8
	if in.Span != want {
		t.Errorf("span = %+v, want %+v", in.Span, want)
	}
}

func TestStringDecoding(t *testing.T) {
	tests := map[string]string{
		`'plain'`:            "plain",
		`'it\'s \\ \n'`:      `it's \ \n`,
		`"tab\there"`:        "tab\there",
		`"\x41\101\u{42}"`:   "AAB",
		`"dollar \$x \"q\""`: `dollar $x "q"`,
		`"\e[0m\q"`:          "\x1b[0m\\q",
	}
	w := newWorker(t)
	for literal, want := range tests {
		file := lower(t, w, "<?php $s = "+literal+";")
		in := file.Functions[0].Blocks[0].Instrs[0]
		got, ok := in.Args[0].(ir.Const)
		if !ok || got.Kind != ir.ConstString || got.Text != want {
			t.Errorf("%s lowered to %v, want %q", literal, in.Args[0], want)
		}
	}
}
