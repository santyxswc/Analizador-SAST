# Design

This document describes the intermediate representation (IR) the analysis runs on and how the PHP frontend lowers a syntax tree into it. The reasons behind the IR are in the architecture decision records under [`docs/adr`](adr/), in particular [ADR 0002](adr/0002-intermediate-representation.md).

Source references: the IR is in `internal/ir`, the lowering is in `internal/adapters/phpfrontend` (`lower.go`, `lower_stmt.go`, `lower_expr.go`). The golden files in `testdata/ir` pair PHP input with the printed IR.

## Intermediate representation

### Units

Lowering one source file produces an `ir.File`. It holds a list of functions, a list of classes, and parse counters (`ErrorNodes`, `MissingNodes`).

An `ir.Function` is the unit of analysis. Its `Kind` is one of:

| Kind | Source |
| --- | --- |
| `FuncMain` | The top-level code of the file. It is always `Functions[0]` and is named `{main}`. |
| `FuncNamed` | `function f() {}`, named with its namespace. |
| `FuncMethod` | A method of a class, interface, trait or enum, named `Class::method`. |
| `FuncClosure` | `function () use (...) {}`, named `{closure:LINE:COL}`. |
| `FuncArrow` | `fn () => expr`, named like a closure. |

A function also records its parameters (name, by-reference, variadic, declared type, promoted), its captures, the enclosing class, `Static`, `Abstract` (declared without a body, so `Blocks` is empty), `Generator` (contains `yield`), the number of temporaries and merge locals, and `Opaque`, the number of `opaque` instructions after `Finish`.

An `ir.Class` records the kind (class, interface, trait, enum), the parent, the interfaces, the traits, the indexes of its methods in `File.Functions` and its declared properties. All names are resolved.

### Values

An operand is a `Value`: a constant or a place that is read.

Constants have a kind: string (decoded value), int and float (text as written), bool, null, and name. A name constant is a named constant or a class reference such as `Foo::BAR`, kept as resolved text.

A place is a storage location written as an access path: a root followed by accessors. A place is a value when read and a destination when written. Writes never go through temporaries.

| Root | Printed | Meaning |
| --- | --- | --- |
| var | `$name` | A variable the programmer wrote. `$this` and the superglobals are variables. |
| temp | `t0` | A temporary. Assigned exactly once. |
| merge | `m0` | A merge local, see below. |
| class | `Name` | A resolved class name, the root of a static property. |

| Accessor | Printed | Meaning |
| --- | --- | --- |
| index | `[key]` | Array element. The key is any value. |
| append | `[]` | Push, only on the left of an assignment. |
| prop | `->name`, `->{key}` | Property. `{key}` when the name is computed. |
| static prop | `::$name`, `::${key}` | Static property. |

Keys and property names are kept even where the analysis does not use them yet. Reading a variable or an access path emits no instruction: the place is the operand. The instruction that uses it reads it at that point.

A value that is not a place, such as the result of a call, cannot start an access path. It is first assigned to a temporary, and the path starts at the temporary (`t1["k"] = 11`).

### Temporaries and merge locals

A temporary holds the result of one instruction and is assigned once. Numbering is per function. Gaps are normal: a temporary created in code that `Finish` removed leaves no instruction behind.

A merge local `m0` is a compiler-made local that several branches assign and that is read after they join. It exists because a temporary cannot be assigned on two paths. These constructs, used as a value, produce one:

* the ternary `a ? b : c` and the short ternary `a ?: b`;
* `a ?? b`;
* `match`;
* `&&`, `||`, `and` and `or`.

```php
$t = $cond ? 'yes' : 'no';
echo $t;
```

```text
b0:
  branch $cond -> b1, b2
b1:
  m0 = "yes"
  jump b3
b2:
  m0 = "no"
  jump b3
b3:
  $t = m0
  echo($t)
  return
```

Merge locals behave like named variables: they may be assigned on several paths, and the analysis joins their state at the merge point. `??=` and `.=` do not use one, because they assign directly to the target.

### Blocks and terminators

A function body is a list of basic blocks. `Blocks[0]` is the entry. A block holds instructions that run in sequence and exactly one terminator.

| Terminator | Printed | Successors |
| --- | --- | --- |
| jump | `jump b3` | One. |
| branch | `branch v -> b1, b2` | Two: true, then false. |
| return | `return [v]` | None. |
| throw | `throw v`, `rethrow` | None. Without a value it re-raises the exception in flight. |
| exit | `exit` | None. The script ends. |

### Exceptional edges

A block may list handlers: blocks control can reach if an instruction of the block throws. They print as `b1: (on throw: b4 b6)`. A handler is a predecessor edge like any other, but it is kept apart from the terminator's successors so the analysis can treat it as an edge taken before the block's effects, not after them. A block inherits the handlers of every try region open where it is created.

How `try` produces them is described under [Lowering PHP](#lowering-php). The model is coarse, see [Approximations and limits](#approximations-and-limits).

### Instructions

Every instruction has an operation, an optional destination, operands, and a source span. In the table, `d` is the destination, `a` an operand.

| Operation | Printed | Meaning |
| --- | --- | --- |
| `OpAssign` | `d = a` | Copy a value into a place. |
| `OpAssignRef` | `d =& a` | `d` becomes an alias of the place `a`. |
| `OpConcat` | `d = concat(a, ...)` | String concatenation of one or more parts. Always n-ary. |
| `OpBinary` | `d = a op b` | Binary operator: arithmetic, comparison, bitwise, `<=>`, `instanceof`. The operator is the PHP text, lower case. |
| `OpUnary` | `d = op a` | Unary operator such as `!`, `-`, `~`. |
| `OpCast` | `d = (int) a` | Cast. The type name is lower case. |
| `OpArray` | `d = array(k => v, v, ...v)` | Array literal. A key is absent for positional elements. `...v` is an unpacked element. |
| `OpCall` | `d = call f(a)` | Function call. |
| | `d = call r->m(a)` | Method call. `?->` for null-safe. |
| | `d = call C::m(a)` | Static call. `C` may be `self`, `parent`, `static`. |
| | `d = new C(a)` | Object creation. A call that returns the object. |
| | `d = call {v}(a)` | Dynamic call: the callee is a value. |
| | `{v}` in a name | A computed class, method or class name. |
| | `name: v`, `...v` | Named and spread arguments. |
| | `call f(...)` | First-class callable syntax. Creates a closure and calls nothing. |
| `OpConstruct` | `[d =] echo(a, ...)` | A language construct that is not a function: `echo`, `print`, `exit`, `eval`, `isset`, `empty`, `unset`, `clone`, `shell_exec`. |
| `OpInclude` | `d = include(a)` | `include`, `include_once`, `require`, `require_once`. The path is the operand. |
| `OpGlobal` | `global $x` | Bind `$x` to the global variable. |
| `OpStatic` | `static $x [= a]` | Bind `$x` to the function's static variable, with an optional initial value. |
| `OpClosure` | `d = closure #N use(a, ...)` | Create a closure from `File.Functions[N]`. The operands are the captured variables, read in the enclosing scope. |
| `OpIter` | `d = iter valid(a)` | One step of a `foreach`. The name is `valid`, `key`, `value`, `key-ref` or `value-ref`. The operand is the iterated value. |
| `OpYield` | `d = yield(v, k)` | `yield`. The result is the value sent in. The key is optional. The `from` form of `yield from` is not printed. |
| `OpCatch` | `d = catch A\|B` | First instruction of a catch handler. Binds the exception to `d`. Destination absent when the catch names no variable. |
| `OpVarRead` | `d = var-read(a)` | Read a variable by computed name: `$$n`, `${expr}`, and `compact()` with non-literal names. |
| `OpVarWrite` | `var-write variable(n, v)` | Write a variable by computed name. |
| | `var-write extract(null, a)` | `extract()`: write unknown names from an array. |
| `OpOpaque` | `[d =] opaque kind(a, ...)` | A construct the frontend does not model. It keeps its operands. |

A `call` carries a `Call` record: the kind (function, method, static, new, dynamic), the resolved name, the receiver or callee value, the class and the `self`/`parent`/`static` word if one was written, the null-safe and partial flags, and the argument flags. For an unqualified function call inside a namespace it also carries `NSName`, the candidate in the current namespace. The printed form shows only `Name`.

### Invariants and the finishing pass

A frontend calls `Function.Finish` once per function. `Function.Verify` then checks the result. The test suite and the fuzz target run it on every lowered function. It reports these violations:

* a block id that differs from its index;
* a block without a terminator, or a terminator with the wrong number of successors (jump 1, branch 2, return, throw and exit 0);
* a branch without a condition;
* an edge to a block that does not exist, or predecessor lists that disagree with the edges;
* an instruction or terminator without a source span;
* an instruction whose operands do not fit its operation: missing destination, wrong operand count, a `nil` operand, array keys that do not match the values, call argument flags that do not match the arguments, `assign-ref` from something that is not a place;
* a temporary that is out of range or assigned more than once;
* a temporary used on some path before it is assigned. This is a forward must-analysis. A handler edge can be taken before the block ran, so a handler may rely only on what held at the entry of the block that lists it;
* an abstract function that has blocks, or a concrete one that has none.

`Finish` does four things, in order:

1. **Jump threading.** Every edge skips blocks that only jump onwards, because lowering creates many such join blocks. A block is skipped only if it has the same handlers as the block that jumps to it. A branch whose two targets become the same block turns into a jump.
2. **Pruning.** A depth-first search from the entry, following successors and handlers, marks the reachable blocks. The others are dropped. Code after `return`, `throw`, `goto` or `break` goes to such blocks.
3. **Reverse postorder.** The remaining blocks are renumbered in reverse postorder. A block precedes its successors except along back edges. For a branch, the true successor comes first, so "then" comes before "else" and a loop body before the loop exit.
4. **Predecessors.** Each block gets its predecessor list, including edges from handlers. `Function.Opaque` is recounted.

Every block of a function that is not abstract ends with a terminator. A block left open at the end of lowering gets a bare `return` at the end of the function's span.

## Lowering PHP

The lowering walks the tree-sitter syntax tree of one file and builds one `ir.Function` at a time. It never fails: a node it does not model becomes an `opaque` instruction whose operands are still lowered.

The tables describe the shape of the output. Instruction names are those of the table above.

### Statements

| PHP construct | How it is lowered |
| --- | --- |
| Top-level code | The body of `{main}`. |
| Inline HTML, `<?php`, `?>`, empty statement | Nothing. |
| `<?= expr ?>` | `echo(expr)`. The grammar has no node for the echo, so the statement is an echo when the bytes before it, ignoring whitespace, end with `<?=`. |
| `<?= $a, $b ?>` | One `echo` with both operands, see limits. |
| `echo a, b` | One `echo` construct with every operand. |
| Alternative syntax (`if: endif`, `foreach: endforeach`, `while: endwhile`, `for: endfor`, `switch: endswitch`) | Same lowering as the braced form. |
| Expression statement | The expression is lowered and its value dropped. |
| `if / elseif / else` | The condition is lowered as control flow (see below). Each arm jumps to a common block. Without `else`, the false edge of the last test goes to that block. |
| `while` | Blocks: head, body, exit. The head evaluates the condition. `continue` goes to the head. |
| `do { } while` | Blocks: body, test, exit. `continue` goes to the test. |
| `for (init; cond; update)` | The initializer runs in the current block. Blocks: head, body, update, exit. In `a, b, c` only the last expression decides the condition, the others are evaluated first. An empty condition jumps to the body. `continue` goes to the update. |
| `foreach ($e as $v)` | `$e` is evaluated once before the loop. The head has `t = iter valid($e)` and a branch. The body starts with `$v = iter value($e)`. |
| `foreach ($e as $k => $v)` | As above, with `$k = iter key($e)` before the value. |
| `foreach ($e as &$v)` | `$v = iter value-ref($e)`. |
| `foreach ($e as [$a, $b])` | `t = iter value($e)`, then the destructuring of `t`. |
| `foreach` with a target that is not a plain place | The iter result goes to a temporary, which is then stored in the target. |
| `switch` | The subject is evaluated once. The case values are tested in order with `==`, each test a branch to the case body or to the next test. `default` is the target when no test matches, or the exit when there is none. Bodies are laid out in source order and each falls through into the next. The last one goes to the exit. |
| `break`, `continue` inside `switch` | Both go to the exit, as in PHP. |
| `break N`, `continue N` | A jump to the target of the Nth enclosing loop or switch. If there are fewer, the statement is dropped. Finally bodies of the try regions left on the way are lowered first. |
| `goto L`, `L:` | A block per label, created at the first mention. `goto` jumps to it. The label statement jumps to it and continues there. |
| `return v` | `v` is lowered, any finally bodies pending between here and the function are lowered inline, then `return v`. If a finally body is pending and `v` is a variable or another non-temporary place, it is first copied to a temporary, so the finally body cannot change the returned value. |
| `exit`, `die` as a statement | `exit(args)` construct, then an `exit` terminator. |
| `throw e` | A `throw` terminator with the value. As an expression it lowers the same way and its value is `null`, so `$x ?? throw ...` works. |
| `try / catch / finally` | See below. |
| `unset(a, b)` | One `unset` construct with the places as operands. An operand that is not a place is lowered for its effects. |
| `global $a, $b` | One `global` instruction per variable. |
| `static $a = v, $b` | One `static` instruction per variable. The initial value is an operand. |
| `declare(...)` | The directive is ignored. Nested statements are lowered. |
| `namespace N;` and `namespace N { }` | Sets the current namespace and clears the imports. The braced body is lowered in place. |
| `use A\B as C`, `use function`, `use const`, group `use A\{B, C as D}` | Recorded for name resolution. No instruction. |
| `const X = ...` | Nothing. |
| Any other statement | `opaque` with the grammar name of the node. |

**Conditions.** `cond` lowers an expression as branches. `!e` swaps the targets. `a && b` and `a and b` test `a` and go on to a block that tests `b`. `a || b` is the dual. The result is a chain of branches, one per operand, with no value computed. Any other expression is lowered normally and the block ends in `branch value -> true, false`.

**try / catch / finally.** The lowering creates these blocks and regions.

1. An `after` block. With a `finally`, also a `join` block and a `rethrow` block.
2. An outer region. With a `finally`, its handler is the `rethrow` block. It also records the finally body, so that leaving the region by `return`, `break` or `continue` can run it.
3. One catch entry block per `catch` clause, and an inner region whose handlers are those entries.
4. An empty entry block for the try body, followed by a first block. The entry exists so that the handlers see the state before any statement of the body ran. An exception can be thrown before anything was assigned.

Every block created while a region is open lists that region's handlers. Inside a region, each statement of a body starts in a new block once the current block has instructions. A handler therefore sees the state after some statement and not only the state at the end of the body.

The try body ends with a jump to `join`, or to `after` if there is no `finally`. Each catch entry starts with `catch T1|T2` bound to the catch variable, then the catch body, then a jump to the same target. Catch bodies are lowered with only the outer region open, so an exception inside a catch reaches the `rethrow` block but not the sibling catches.

The finally body is lowered once per way out. `join` gets a copy followed by a jump to `after`. `rethrow` gets a copy followed by a `rethrow` terminator. A `return`, `break` or `continue` that leaves the region gets a copy inline, innermost region first, before its own jump. Copies are lowered outside the region they belong to.

```php
function f($x) {
    try {
        return work($x);
    } finally {
        cleanup();
    }
}
```

```text
b0:
  jump b1
b1: (on throw: b3)
  jump b2
b2: (on throw: b3)
  t0 = call work($x)
  t1 = call cleanup()
  return t0
b3:
  t3 = call cleanup()
  rethrow
```

`b1` is the empty entry block. `b2` returns after its own copy of `cleanup()`. `b3` is the `rethrow` block. The normal exit to `join` is unreachable here, so `Finish` removed it with its copy of the finally body, which is why `t2` is missing.

### Expressions

| PHP construct | How it is lowered |
| --- | --- |
| Variable, `$a[k]`, `$a[]`, `$o->p`, `$o?->p`, `C::$p`, `$c::$p` | A place. No instruction. `?->` in a property read is lowered like `->`. |
| `$$n`, `${expr}` read | `t = var-read(n)`. Inside a string, `"${name}"` is the variable `name`. |
| Integer, float, bool, null | A constant. |
| Bare name (`FOO`, `\A\B`) | A name constant, as written without a leading backslash. |
| Single-quoted string | A string constant. Only `\\` and `\'` are decoded. |
| Double-quoted string | Escape sequences are decoded (`\n`, `\x41`, octal, `\u{...}`). Interpolated parts are operands of one `concat`. Adjacent constants are merged and empty ones dropped. If one part remains, no `concat` is emitted. |
| `"$a[key]"`, `"{$a['k']}"`, `"$o->p"`, `"{$o->m()}"` | The access path or the call result is an operand of the `concat`. In `"$a[key]"` the key is a string. |
| Heredoc | Lowered like a double-quoted string. The line breaks between content nodes are restored as constants. |
| Nowdoc | A string constant, without interpolation. |
| `` `cmd $x` `` | `t = concat(...)`, then `shell_exec(t)`. |
| `a . b . c` | The left-leaning chain is walked iteratively and lowered as one `concat(a, b, c)`. Constant neighbours are merged. |
| Other binary operator | `t = a op b`, with the operator in lower case. |
| `-a`, `!a`, `~a`, `+a` | `t = op a`. |
| `(int) a` and other casts | `t = (int) a`. |
| `@expr`, `(expr)` | The inner expression. |
| `a, b` | Both are lowered. The value is the last. |
| `clone a`, `print a` | A `clone` or `print` construct with a result. |
| `include`, `include_once`, `require`, `require_once` | `t = include(path)` (or the matching name). |
| `Foo::BAR` | A name constant `Resolved\Foo::BAR`. |
| `Foo::class`, `self::class`, `parent::class` | A string constant with the resolved class name. |
| `static::class` | A name constant `Class::class`. |
| `$obj::BAR` and other computed classes | The class expression is lowered for its effects. The value is the name constant `?::BAR`. |
| `a instanceof C` | `t = a instanceof C`, with the class resolved. A computed class is lowered as a value. |
| `[a, 'k' => b, ...c]` | `t = array(a, "k" => b, ...c)`. |
| `a ? b : c` | Condition as control flow, then each branch assigns a merge local. The result is the merge local. |
| `a ?: b` | Branch on the value of `a`. The true edge assigns `a` itself to the merge local. |
| `a ?? b` | `s = isset(a)`, branch. True assigns `a`, false assigns `b`. The right side runs only on the false path. A chain `a ?? b ?? c` nests. |
| `a && b`, `a \|\| b`, `and`, `or` as a value | The condition chain described above, then one block assigns `true` and one `false` to a merge local. |
| `match (s) { ... }` | Each arm condition is tested with `===` against the subject, in order. A matching arm assigns its result to a merge local and jumps to the join. `default` is the final else. Without a default, the fallthrough creates `new UnhandledMatchError` and throws it. |
| `$a = v` | The right side is lowered, then `place = v`. The value of the expression is `v`. |
| `$a =& $b` | `$a =& $b`. `=& f()` and `=& new C` have nothing to alias and are plain assignments. |
| `$a op= v` | `t = $a op v`, then `$a = t`. For `.=`, `t = concat($a, v)`. |
| `$a ??= v` | `t = isset($a)`. If set, skip. Otherwise `$a = v`. No merge local. |
| `++$a`, `--$a` | `t = $a + 1`, `$a = t`. The value is `t`. |
| `$a++`, `$a--` | `old = $a`, `t = $a + 1`, `$a = t`. The value is `old`. |
| `[$a, , $b] = v`, `list(...) = v`, `['k' => $a, ...] = v` | One assignment per element from `v[index]` or `v["k"]`. A skipped slot advances the index. Nested patterns recurse. A `&` in a pattern is ignored. If `v` is not a place it is first copied to a temporary. |
| `$$n = v`, `${expr} = v` | `var-write variable(n, v)`. |
| An assignment target that is not a location (a call, for example) | `opaque assign:kind` with the target's operands and `v`. |
| `yield v`, `yield k => v`, `yield`, `yield from e` | `t = yield(v, k)`. `yield from e` is `yield` with the name `from`. The function is marked as a generator. |
| `throw e` | See statements. |

Statements that lower to control flow inside an expression (`?:`, `??`, `match`, `&&`) end the current block, so an expression can span blocks. Operands lowered before the construct stay in the earlier block.

### Calls

**Name resolution.** The lowering follows PHP's rules for the current namespace and imports. A name with a leading backslash is absolute. A name that starts with `namespace\` is relative to the current namespace. Otherwise the first segment is looked up in the `use` imports and replaced, else the namespace is prepended. Class names also handle `self`, `static` and `parent`: the resolved class is the enclosing class (or its parent) and the word is kept in `Relative`.

An unqualified function name follows PHP's fallback. If the name was imported with `use function`, it is the imported name. Outside a namespace it is the name as written. Inside a namespace the call has two candidates: `Name` is the global name and `NSName` is `Namespace\name`. The analysis tries the namespaced one first.

| PHP construct | How it is lowered |
| --- | --- |
| `f(a, b)` | `t = call f(a, b)` |
| `\f(a)`, `A\f(a)`, `namespace\f(a)` | The name is resolved as a qualified name. No second candidate. |
| `$f(a)` | A dynamic call, `call {$f}(a)`. |
| `'f'(a)` | A function call to `f`, not a dynamic call. A string that contains `::` stays dynamic. |
| `[$o, 'm'](a)` | `t = array($o, "m")`, then a dynamic call on `t`. |
| `$o->m(a)` | `call $o->m(a)`. The receiver is a value. |
| `$o?->m(a)` | The same, with the null-safe flag. |
| `$o->$m(a)` | The method name is a value: `call $o->{$m}(a)`. |
| `C::m(a)`, `self::m()`, `parent::m()`, `static::m()` | A static call with the resolved class and the relative word. |
| `$c::m()`, `C::{$n}()` | A computed class or a computed method name, held as a value. |
| `new C(a)` | `t = new C(a)`. |
| `new $c(a)` | The class is a value. |
| `new class(a) extends B { ... }` | The class is declared with the synthetic name `class@anonymous:LINE:COL`. Its methods are lowered. `new` uses that name. |
| `f(name: v)` | The argument flag holds the name. |
| `f(...$args)` | The argument flag marks a spread. |
| `f(...)`, `$o->m(...)`, `C::m(...)` | A call with the partial flag. Printed `call f(...)`. It has no operands. |
| `a \|> f(...)` | A direct call `f(a)`, with the same name resolution. |
| `a \|> expr` | A dynamic call of `expr` with `a` as the only argument. |
| `isset(a, b)`, `empty(a)`, `eval(a)` | `isset`, `empty`, `eval` constructs with the operands. |
| `exit(a)`, `die(a)` | The `exit` construct, then an `exit` terminator. In `a or die()` the construct sits on the false path of the condition. |
| `compact('a', 'b')` | `t = array("a" => $a, "b" => $b)`, when every argument is a non-empty string literal. |
| `compact($names)` | `t = var-read(null, $names)`. |
| `extract($arr)` | `var-write extract(null, $arr)`. The value of the expression is `0`. |

An argument is lowered as a value. Whether the callee takes it by reference is not recorded in the call.

### Declarations

| PHP construct | How it is lowered |
| --- | --- |
| `function f() {}` | A new `FuncNamed` function. It is lowered where it is declared, and nothing is emitted at that point. A function declared inside another function or a method is a separate function, not part of the class. |
| Parameters | Name, by-reference flag, variadic flag and the type text. Default values are not lowered. |
| Constructor promotion | Each promoted parameter adds `$this->name = $name` at the start of the constructor, and `Promoted` is set. |
| `function () use ($a, &$b) {}` | A new `FuncClosure` function. The parent emits `t = closure #N use($a, $b)`, which reads the captured variables. The captures record which are by reference. |
| `fn ($x) => expr` | A new `FuncArrow` function whose body is `return expr`. Captures are computed after the body is lowered: every variable the body reads or writes that is not a parameter, `$this` or a superglobal, by value, sorted by name. A nested arrow function's captures count as uses in the outer one, so they propagate outwards. |
| `static function` and `static fn` | The function is marked static. |
| `class`, `interface`, `trait`, `enum` | A class record. Parent is the first `extends` name of a class. For an interface, `extends` names are its interfaces. `implements` adds interfaces. `use T;` in the body adds traits. Properties are recorded with their static flag. |
| Methods | A `FuncMethod` function named `Class::method`. `$this` is the variable `this`. A method without a body (abstract, interface) is lowered as abstract. |
| `abstract function m();` | `Abstract` is set and there are no blocks. |
| Anonymous class | See calls. |
| `global $x` | See statements. Writes to `$GLOBALS['x']` are ordinary index accesses on the variable `GLOBALS`. |
| Generators | Any function containing `yield` is marked `Generator`. A `yield` is an ordinary instruction and the function body is lowered as straight-line code with its normal control flow. |
| References | `=&` becomes `assign-ref`. By-reference parameters, captures and `foreach` targets are flagged on the function or the `iter` name. |
| Variable variables | `var-read` and `var-write`, see expressions. |

Closures and classes inside a `finally` body that is lowered several times are declared once.

## Approximations and limits

* **Exceptional control flow is coarse.** Every block inside a try body lists every catch of every try that is open at that point as a handler. There is no matching of exception types: a `catch (A)` handler is reachable from any block of the body even when the code can only throw `B`. Blocks that cannot throw also list handlers. The `catch` type is kept on the `catch` instruction as text.
* **Evaluation order is simplified.** A place is the operand of the instruction that uses it and is read there, not where it appears in the source. In `f($i, $i++)` the first argument is read after the increment. Operands that are not places (calls, concatenations) are computed in source order.
* **Property hooks are not lowered.** Class members other than methods, property declarations and trait uses are ignored. Class constants and enum cases are not recorded in the class.
* **Several expressions are never lowered.** This covers constant declarations, attribute arguments, default parameter values and property default values. Taint cannot flow through them in this model.
* **`declare` directives are ignored.** Statements inside a `declare` block are lowered.
* **Names are resolved at lowering time only.** Constants are kept as written, with the leading backslash dropped. They are not resolved against the namespace.
* **Nullsafe property reads are plain reads.** The null-safe flag exists only on method calls.
* **`break N` beyond the nesting is dropped.** The lowering does not report it.
* **References are marked, not tracked.** `assign-ref` records the alias, and by-reference parameters and captures are flagged. An argument passed to a by-reference parameter is not distinguished at the call site, and a `&` inside a destructuring pattern is ignored.
* **Generators are not unrolled.** A `yield` does not split the function into resumption points.
* **Depth limit.** The recursion over nested statements and expressions stops at `maxLowerDepth` (500). Deeper code becomes an `opaque` instruction named after the node kind, and its operands are not lowered.
* **Finally budget.** Each way out of a `try ... finally` copies the finally body. Nested statements multiply the copies. After `maxFinallyCopies` (256) copies in one file, further exits get an `opaque finally()` instruction in place of the body.
* **Opaque instructions are counted.** `--stats` prints the number of opaque instructions and the functions that contain one, so coverage is measured and not assumed.
* **Parse errors become opaque instructions.** tree-sitter recovers from syntax errors and leaves `ERROR` nodes. The lowering turns each into an `opaque ERROR(...)` with the expressions found inside it. The counts are in `File.ErrorNodes` and `File.MissingNodes`.
* **`<?= $a, $b ?>`.** This is valid PHP that the grammar reports as an error. The lowering recovers it as one `echo`, but the operand split follows the parser's error recovery and is not exact. `testdata/ir/templates.ir` shows the result for `<?= $item['name'], ' ', $item['price'] ?>`.
* **Heredoc indentation.** The closing marker's indentation is not removed from the constant parts, so the constant keeps leading spaces that PHP strips.

## Inspecting the IR

`sink-php dump ir <file>` prints the IR of every function in a file. Each function starts with `# N func name(params):`, where N is its index in `File.Functions`. A `closure #N` instruction refers to that index.

`sink-php dump cfg <file>` prints the control-flow graphs in Graphviz format, one cluster per function. Exceptional edges are dashed. Render it with:

```sh
sink-php dump cfg app.php | dot -Tsvg > cfg.svg
```

Example, the one from the ADR.

```php
$id  = $_GET['id'];
$sql = "SELECT * FROM users WHERE id = $id";
if ($admin) {
    $sql .= " AND active = 1";
}
$db->query($sql);
```

`sink-php dump ir` prints:

```text
# 0 func {main}():
b0:
  $id = $_GET["id"]
  t0 = concat("SELECT * FROM users WHERE id = ", $id)
  $sql = t0
  branch $admin -> b1, b2
b1:
  t1 = concat($sql, " AND active = 1")
  $sql = t1
  jump b2
b2:
  t2 = call $db->query($sql)
  return
```

The golden files that the test suite compares against are in `testdata/ir`, one pair of `.php` and `.ir` files per area: control flow, exceptions, expressions, calls, functions, places and templates.
