# Design

This document describes the intermediate representation (IR) the analysis runs on, how the PHP frontend lowers a syntax tree into it, and the taint analysis that runs on the IR. The reasons behind the IR are in the architecture decision records under [`docs/adr`](adr/), in particular [ADR 0002](adr/0002-intermediate-representation.md).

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

## Taint analysis

The taint analysis is a forward dataflow analysis over the IR. It analyzes every function of the scanned files, writes a summary of what each function does with its inputs, and uses the summaries at call sites, so taint is followed across functions, methods, closures and `include` statements. Which APIs are sources, sinks, sanitizers and propagators comes from a model loaded from rule files ([ADR 0003](adr/0003-rule-format.md)); the engine knows nothing about PHP names. A finding is one source reaching one sink of a kind that the data is still tainted for.

Source references: the solver is `internal/dataflow/solve.go`. The analysis is in `internal/taint`: `model.go` (the model), `fact.go` (abstract values), `transfer.go` (one function), `engine.go` (summaries and the fixpoint), `program.go` (the index of the program) and `include.go` (includes and globals). `engine_test.go` states the guaranteed behaviour as PHP snippets with the findings they must produce.

### The dataflow solver

`dataflow.Solve` is generic in the state it propagates. An `Analysis[F]` provides `Entry` (the state on entry to the function), `Join` (merge an incoming state into the one a block has, and say whether it changed) and `Transfer` (the state after a block, given the state before).

Blocks are numbered in reverse postorder. The worklist is a heap that yields the lowest block id first, so predecessors are visited before successors except around loops. A block is analyzed again only when the join into it changed its state. The result is the state on entry to every block and, for each block, whether any path reaches it. Unreachable blocks keep the zero state and are not reported on.

States are values. The solver gives the same state to several blocks, so `Join` and `Transfer` return new states and never change their inputs. An exceptional edge carries the state after the block, like a normal edge. This matches the IR, where every block of a `try` body lists its handlers ([Exceptional edges](#exceptional-edges)).

Termination needs a join that is monotone over a lattice of finite height. As a defence the solver stops after 1000 visits per block of the function and returns an error. The taint analysis counts such functions in `Stats.NotSolved` and uses the states reached so far.

### Abstract values

**Kinds.** `Kinds` is a bitset with one bit per taint kind of the model, at most 32. A set of kinds says what a value is still tainted for. Sanitizers remove bits.

**Items and facts.** An `item` is taint from one origin: a label, an origin, a set of kinds and a provenance chain. A `fact` is the taint of one value, a small set of items with at most one item per label and origin. A nil fact is clean. Facts are immutable.

| Label | Meaning |
| --- | --- |
| `labelSource` | Real taint: data read from a source of the model. |
| `labelThis` | `$this` on entry to the function being analyzed. |
| `labelParam + i` | Parameter `i` on entry. |

The last two are symbolic. They stand for "whatever the caller passes" and exist to build the summary of the function ([Calls and summaries](#calls-and-summaries)). Only `labelSource` items become findings.

**Origins.** An origin is the file and span of the instruction that read the source, plus, inside an included file, the code that included it ([Includes and globals](#includes-and-globals)). Real taint from two origins stays in two items, so a sink that two sources reach is reported once for each. Two sources read by the same instruction share an origin and are one item: `echo $_GET['a'], $_GET['b']` gives one finding, which names the first.

A fact tells at most 8 origins apart per label. Taint from a further origin is added to the kinds of the first item with that label. It is still tracked, but it is reported under the first origin.

Joining two facts unites the kinds of items with the same label and origin and keeps the provenance of the item that was there first.

**Cells and fields.** A `cell` is the taint of one variable: a `whole` fact for the value as a whole, and a list of fields written one by one. The analysis is field sensitive one level deep.

| Accessor | Treated as |
| --- | --- |
| `$o->name` | field `->name` |
| `Class::$name` | field `::name` |
| `$a['key']`, `$a[3]` with a constant key | field `[key`, `[3` |
| `$a[$k]`, `$a[]`, `$o->$p` | no field: the whole value |
| `$a['x']['y']` and deeper | the first field, `[x`: the deeper path adds to it |

Reading a field returns the whole fact joined with the fact of that field, so taint written to the array as a whole is seen through every key. Reading with a computed key returns everything reachable from the variable. Writing to a field replaces it, unless the path is deeper than one level, in which case it adds. Writing to the whole variable replaces the cell. Writing through a computed key or an append adds to the whole fact.

A cell tracks at most 16 fields. A field written past that bound is joined into the whole fact. When a join would exceed the bound, all fields fold into the whole fact. A field that the whole fact already covers is not kept, which also keeps this fold from undoing itself on the next join.

**State.** A `state` maps a variable to its cell. Only tainted variables have an entry. Keys are `$name` for variables, `t<N>` and `m<N>` for temporaries and merge locals, `c:class::name` for static properties, and `*` for the wildcard entry ([Transfer functions](#transfer-functions)).

**Finite height.** Within one function the keys of a state come from the program text, a cell has at most 16 fields, a fact has at most 8 origins per label, and a kind set has at most 32 bits. Joining only adds to these. The lattice is therefore finite and the solver reaches a fixpoint.

### Transfer functions

`transfer.go` applies one instruction at a time. A place that is a temporary does not get a trace step; a variable or a static property does.

| Instruction | Effect on taint |
| --- | --- |
| `assign`, `assign-ref` | Copy. Between two whole variables or temporaries the cell is copied with its fields. Any other form assigns the flat taint of the value read. `assign-ref` is a copy too: the alias is not tracked. |
| `concat`, `opaque` | The join of the taint of all operands. |
| binary | Clean. This covers arithmetic, comparison, bitwise, `<=>` and `instanceof`. It also covers `+` on arrays, which joins their elements in PHP. That is a known miss. |
| unary | Clean, except the error suppression `@`, which keeps the taint of its operand. |
| cast | `(string)`, `(binary)`, `(array)` and `(object)` keep the taint. `(int)`, `(float)`, `(bool)` and the others give clean data. |
| array literal | Elements with a constant key become fields. Positional elements are numbered `0, 1, ...`. After an explicit integer key, a spread (`...$x`), or a computed key, positional elements and spread elements go into the whole fact. The taint of a computed key also goes into the whole fact. |
| call | See [Sources, sinks and flows](#sources-sinks-and-flows) and [Calls and summaries](#calls-and-summaries). `f(...)` is a closure creation and gives clean data. |
| `echo`, `print`, `exit`, `eval`, `shell_exec` | Sinks of the model. The result is clean. |
| `isset`, `empty` | Clean. |
| `unset` | Removes the cell of a variable, or the field of `$a['x']` and `$o->x`. A deeper path is ignored. |
| `clone` | The flat taint of the operand. |
| `include` | The path is checked as a sink of the `include` construct, then the included files are followed ([Includes and globals](#includes-and-globals)). The result is clean. |
| `global $x` | The variable gets what the global store holds for it, replacing what was there ([Includes and globals](#includes-and-globals)). |
| `static $x = a` | The taint of `a`. |
| closure | Records what the closure captures. The result is clean ([Calls and summaries](#calls-and-summaries)). |
| `iter` | `valid` is clean. `key` is the taint of the keys: for a variable that holds an array the program built, the whole fact only, so the keys are clean unless the whole array is tainted; for a source such as `$_GET`, or an access with a path, all the taint. Any other step is the taint of the iterated value. |
| `yield` | The yielded value is recorded in the summary as returned. The key is ignored. The value sent in is clean. |
| `catch` | The exception variable is clean. Exceptions do not carry taint. |
| `var-read` (`$$n`) | The join of the taint of every variable in scope, and of the wildcard entry. The name is unknown, so it may be any of them. |
| `var-write` (`$$n = v`, `extract($a)`) | The taint of the value is added to the wildcard entry `*`. |

The wildcard entry is never cleared, and every read of a named variable includes it. After `extract($_GET)` or `$$name = ...`, a read of any variable is tainted, including one that was assigned a constant afterwards. The trace then shows the `extract()` step:

```php
<?php
extract($_GET);
$title = 'safe';
echo $title;
```

```text
a.php:4:1: Untrusted data from `$_GET` reaches `echo` [php/reflected-xss]
    echo $title;
      1. a.php:2  user input enters through `$_GET`
      2. a.php:4  reaches `echo`
```

Fields and keys behave as follows:

```php
<?php
$row = ['id' => 7, 'name' => $_GET['n']];
echo $row['id'];
echo $row['name'];
echo $row[$k];
$a = ['safe', $_GET['q']];
echo $a[0];
echo $a[1];
```

```text
ex.php:4:1: Untrusted data from `$_GET["n"]` reaches `echo` [php/reflected-xss]
    echo $row['name'];
      1. ex.php:2  user input enters through `$_GET["n"]`
      2. ex.php:2  assigned to `$row`
      3. ex.php:4  reaches `echo`
ex.php:5:1: Untrusted data from `$_GET["n"]` reaches `echo` [php/reflected-xss]
    echo $row[$k];
      1. ex.php:2  user input enters through `$_GET["n"]`
      2. ex.php:2  assigned to `$row`
      3. ex.php:5  reaches `echo`
ex.php:8:1: Untrusted data from `$_GET["q"]` reaches `echo` [php/reflected-xss]
    echo $a[1];
      1. ex.php:6  user input enters through `$_GET["q"]`
      2. ex.php:6  assigned to `$a`
      3. ex.php:8  reaches `echo`
```

`$row['id']` and `$a[0]` are clean. `$row[$k]` is read with a computed key, so it sees every field.

### Sources, sinks and flows

The model has four kinds of entries. A matcher selects the calls an entry applies to: a function by name, a method by class and name, or a construct. Names compare in lower case without a leading backslash.

**Sources by variable.** A read of a variable named by a source, such as `$_GET`, `$_GET['id']` or `$_GET['a']['b']`, is always tainted for the kinds of the source. The state is not consulted. A write to such a variable is ignored. The first trace step is `user input enters through` followed by the expression.

**Sources by call.** The return value of a matched call is tainted. The step is `user input is returned by`.

**Sinks.** A sink says which argument position of a matched call must not receive data tainted for one kind. The position is an index or all arguments. A position is matched against the arguments of the call as follows.

* A positional argument at the index.
* A named argument whose name equals the `param` of the sink, compared without regard to case.
* An unpacked argument `...$x` that comes at or before the index, because it may fill that position.

Constructs are sinks the same way. For `include` the path is the checked argument.

**Flows.** A flow moves taint from a position (an argument, all arguments or the receiver) to the return value or to the receiver, removing some kinds on the way. A sanitizer is a flow that removes kinds. A propagator removes none. A flow to the receiver is a weak write: it adds to the receiver and removes nothing from it.

**Unknown code.** A call that no function of the program declares and that no entry of the model sources or flows is unknown code. Its result is the join of the taint of every argument and of the receiver. The step is `returned by`. A call whose callee is computed (`$f($x)`, `$obj->$m()`) is unknown code. Arguments and the receiver are not changed by the call. An entry that only names the call as a sink does not stop the default, so `$db->query($x)` gives a tainted result when `$x` is tainted. An entry that is a source or a flow does stop it: the result is only what the entries say. This is why a function that is modelled as returning a number, such as `count`, is listed in the model as a flow that removes every kind.

**Method matching.** The receiver class of a call is known in these cases only:

* `$this` inside a method of a class.
* A parameter with a declared class that is not by-reference or variadic.
* A variable, or a temporary, that every assignment in the function sets to `new C` for one class `C`.
* A static call `C::m()` or `new C`, where `C` is named.

`inferTypes` makes the last two decisions without following the flow, so a variable assigned `new A` in one branch and anything else in another has no known class. A class is accepted only if the program declares it or the model names it.

With a known class, a model entry for a method applies when the class is, extends or implements the class of the entry. The hierarchy comes from the classes of all files of the program, through parents, traits and interfaces. A built-in class that the program does not declare, such as `PDO`, is a name only: `class Db extends PDO` makes `Db` match entries for `PDO`.

With an unknown receiver, an entry applies only when it has `unknown-receiver: match`. The rule packs use it for the methods of the SQL classes that have common names (`query`, `exec`, `prepare`). Findings from such a match are less certain, as the receiver may be a class that is not a database.

The model applies when the program does not declare the callee. If it does, the summary is used and the entries of the model for that name are not consulted. The exception is a callee guessed from the method name, below.

### Calls and summaries

**Labels.** At the entry of a function or method every parameter gets a `labelParam + i` item with all kinds, and `$this` gets a `labelThis` item. Closures, arrow functions and top-level code start from what they capture instead.

**Summary.** After the fixpoint of its own dataflow, the analysis walks every reachable block once more, with `report` set. Sinks are checked and the summary is built in that pass. A summary records:

| Field | Meaning |
| --- | --- |
| `paramToReturn[i]` | The kinds of parameter `i` that reach the return value. |
| `thisToReturn` | The kinds of `$this` that reach the return value. |
| `paramToThis[i]` | The kinds of parameter `i` that end up stored in `$this`. |
| `returnSource`, `thisSource` | Real taint the function returns, or stores in `$this`, on its own. |
| `paramSinks[i]`, `thisSinks` | The sinks that parameter `i`, or `$this`, reaches, with the trace from the entry of the function to the sink. A sink inside a callee is included. |

`return` and `yield` count as returning. `$this` is read at every `return` and `throw`. Fields of `$this` are not told apart in a summary: a method sees the object as a whole, and a caller passes the flat taint of the receiver.

**Applying a summary.** At a call, for each target function:

* The result holds `returnSource`, the kinds of the receiver allowed by `thisToReturn`, and, for each argument bound to a parameter, the kinds allowed by `paramToReturn`. Each part gets a `returned by` step.
* Each argument is checked against the sinks of the parameter it is bound to, and the receiver against `thisSinks`. A tainted value that reaches one is a finding when its taint is real, or a sink in the summary of the caller when it carries a label.
* What the callee stores in `$this` (`thisSource` and `paramToThis`) is written to the receiver with a weak write, with the step `stored in the object by`.
* For `new C(...)`, the value of the call is what the constructor stored. A class of the program without a constructor gives clean data.

**Binding arguments to parameters.** A named argument goes to the parameter of that name. A positional argument goes to the parameter at its position, or to the variadic parameter if it is past the last one. An unpacked argument may fill every parameter from its position on.

**Resolving the targets.**

| Call | Targets |
| --- | --- |
| `f()` | Functions of the program with that name. In a namespace the namespaced candidate comes first, then the global one. If several files declare the name, those of the calling file win. |
| `C::m()`, `new C`, receiver of known class | The method of the class or, failing that, the nearest inherited one. |
| `$x->m()`, class unknown | Every method of the program called `m`, if there are at most 3 and the name does not start with `__`. The callee is guessed, so the model is applied as well. |

When the callee was guessed, a sink that a summary already reported for the call is not reported again through the model entry of the same kind. A wrapper such as `Db::query($sql)` that calls `$this->pdo->query($sql)` is reported once, at the inner call:

```php
<?php
class Db {
  function query($sql) {
    return $this->pdo->query($sql);
  }
}
function find($db) {
  $db->query('SELECT ' . $_GET['c']);
}
```

```text
w.php:4:12: Untrusted data from `$_GET["c"]` reaches `->query()` [php/sql-injection]
    return $this->pdo->query($sql);
      1. w.php:8  user input enters through `$_GET["c"]`
      2. w.php:8  passed to `->query()`
      3. w.php:4  reaches `->query()`
```

An object keeps its taint across calls:

```php
<?php
class Greeting {
  private $name;
  function __construct($name) { $this->name = $name; }
  function render() {
    echo $this->name;
  }
}
$g = new Greeting($_GET['n']);
$g->render();
```

```text
g.php:6:5: Untrusted data from `$_GET["n"]` reaches `echo` [php/reflected-xss]
    echo $this->name;
      1. g.php:9  user input enters through `$_GET["n"]`
      2. g.php:9  assigned to `$g`
      3. g.php:10  passed to `->render()`
      4. g.php:6  reaches `echo`
```

**Fixpoint over the program.** `run` keeps a queue of units, one per function with a body, initially all of them. It analyzes a unit and compares the new summary with the old one. Traces are not compared, because they explain a flow and do not change it. If the summary changed, every unit that used it (its dependents, recorded when a summary is applied) goes back in the queue. The same happens to the files and closures that a unit hands taint to, when their captured state grows, and to the readers of the global store when it grows. Summaries only grow, so the process ends. As a defence, a unit is analyzed at most 12 times; a unit that is still queued after that keeps its last results and is counted in `Stats.NotSettled`.

Recursion and mutual recursion need no special case: the first analysis of a callee sees an empty summary, and the caller is analyzed again when it grows. Order is deterministic: units are in file and function order, and sets of units are sorted by id.

**Closures.** A closure is analyzed once, from what it captures at the point that creates it (its `use` variables and `$this`). Only real taint is passed on: a closure runs for several callers, so taint that depends on the inputs of the creating function is left out. The parameters of a closure are clean. A call `$f($x)` is a dynamic call, so the closure's summary is not used; a closure is only analyzed for sinks that its captured data reaches, and for sources inside it.

### Includes and globals

An included file runs in the scope of the `include` statement, so the top-level code of the file is analyzed once, as a unit, for everything that includes it.

**Resolution of the path.** The path operand is flattened through the concatenations that built it into pieces that are constant text or unknown. The pieces become a pattern: constant text must match as written, and an unknown piece stands for one path segment (any text without `/`). What comes before the first constant piece says where the path starts, which is not known, so the pattern may match at any directory boundary. Leading `/`, `./` and `../` of the first constant piece are dropped for the same reason.

| Path | Files followed |
| --- | --- |
| One literal (`'lib.php'`, `'inc/db.php'`) | The file at that path relative to the including file, if the program has it. Otherwise every file whose path is the text or ends with `/` and the text. |
| `__DIR__ . '/lib/db.php'`, `ROOT . 'lib/db.php'` | Every file whose path is `lib/db.php` or ends with `/lib/db.php`. |
| `ROOT . 'pages/' . $name` | The files directly inside a directory `pages`. |
| `'pages/' . $page . '.php'` | The `.php` files directly inside a directory `pages`. |
| `$dir . $page . '.php'`, `include $page` | None. The constant text fixes no directory, so the pattern would match every file. The include is not followed. |

An include is followed to at most 16 files; a pattern that matches more is not followed at all. The including file itself is never a target.

**What is handed over and what is taken back.** The included file starts from the real taint of the variables of the including code (and its static properties), with each origin marked with the including unit. When the file ends, it leaves back only the variables its code writes, directly or through its own includes. The includer takes back the taint that started inside the file, and the taint that the includer itself brought in. What other includers brought into the shared file is not returned. Without the mark, a page that sets `$html` from user input would make the shared `lib.php` return tainted `$html` to a page that set it to a constant.

```php
<?php
$title = $_GET['t'];
require __DIR__ . '/view.php';
```

```php
<?php
echo "<h1>$title</h1>";
```

```text
view.php:2:1: Untrusted data from `$_GET["t"]` reaches `echo` [php/reflected-xss]
    echo "<h1>$title</h1>";
      1. index.php:2  user input enters through `$_GET["t"]`
      2. view.php:2  reaches `echo`
```

The finding is at the sink, in `view.php`; the first trace step is in `index.php`.

**Globals.** `global $x` in a function reads a store of the variables of the global scope. The store is the join of the state at the end of the top-level code of every file, without the taint that came in through an include. Which script ran before is not known inside a function, so any file may have set the variable. The store is not written by functions. When it grows, the functions that read it are analyzed again.

### Findings and traces

A finding is located at the sink: the `echo` or the call that reaches it. When the source is in a caller or another file, the finding is still at the sink, and the first step of the trace is where the data entered.

A finding is one source and one sink. The key is the location of the sink, the location of the first trace step and the rule. A flow found through several callers, or through the model and a summary, is reported once. The same sink reached by several sources is reported once for each. A kind that the model has no rule for is not reported.

The message is ``Untrusted data from `$_GET["name"]` reaches `echo` ``. It names the expression of the first step. It is `Untrusted data reaches ...` when the first step has none.

A trace is a chain of steps, from the source to the sink. A step is added when:

| Event | Step text |
| --- | --- |
| A source variable is read | `user input enters through` the expression |
| A source call returns | `user input is returned by` the call |
| A value is assigned to a variable or a static property | `assigned to` the place |
| A flow of the model moves it | `passes through` the call |
| A flow stores it in the receiver | `stored in the object by` the call |
| Unknown code, or a summary, returns it | `returned by` the call |
| A summary stores it in the receiver | `stored in the object by` the call |
| A summary says the argument reaches a sink | `passed to` the call, followed by the steps of the callee |
| `extract` or a computed variable name is written | `spread into variables by` `extract()`, or `written to a variable chosen at run time` |
| The sink | `reaches` the sink |

Assignments to temporaries add no step. A step at the same file and span as the previous one is not added, so the lines of one statement collapse. Steps are never reordered; they follow the one path along which the item was first found. When facts join, the provenance of the item that was there first stays, so the trace of a finding that two paths could produce shows one of them.

A provenance chain holds at most 40 steps, which keeps loops from growing it. The trace that a summary carries for one sink, joined with the steps of the caller, is cut to 24 steps, keeping the first 12 and the last 12.

The findings are sorted by file, line, column, rule and then the location of the source, so a run on the same input gives the same output.

```php
<?php
function show($msg) {
  $html = "<p>$msg</p>";
  echo $html;
}
show($_POST['m']);
```

```text
callee.php:4:3: Untrusted data from `$_POST["m"]` reaches `echo` [php/reflected-xss]
    echo $html;
      1. callee.php:6  user input enters through `$_POST["m"]`
      2. callee.php:6  passed to `show()`
      3. callee.php:3  assigned to `$html`
      4. callee.php:4  reaches `echo`
```

### What the analysis does not do

* **No path sensitivity.** A condition does not change the state. A guard such as `is_numeric($id)` followed by `exit` does not clear the taint.
* **No quoting context.** A sanitizer removes its kinds wherever the value is used. A value escaped for a quoted SQL string and then used without quotes is considered safe.
* **`+` on arrays is clean.** Binary operators give clean data, although `+` joins arrays.
* **No aliasing.** `$b =& $a` is a copy at that point. A later write through one name is not seen through the other. Assigning an object copies its cell.
* **Fields one level deep.** `$a['x']['y']` and `$a['x']['z']` are one field. Fields written inside a method are summarized as the object as a whole.
* **Callbacks.** The parameters of a closure are clean. A closure passed to `array_map` or `usort` is not given the taint of the array. Data a closure captures that depends on the parameters of the creating function is dropped.
* **Output through parameters.** A callee does not write back to its arguments. Only the receiver is updated. Taint that a function stores in an object it receives as a parameter, or in a by-reference parameter, is lost to the caller.
* **Functions do not write globals.** `global $x; $x = ...` in a function does not reach the store. Static properties are tracked inside one function and through includes, not between functions.
* **Exceptions carry no taint.** The variable of a `catch` is clean.
* **No second-order flows.** Data from a database, a session or a file is not a source, unless the model names the call that reads it.
* **Dynamic includes with no constant part are not followed**, and neither is a path that ends in constant text that matches no file.
* **Dynamic calls are unknown code.** `$f($x)` and `$obj->$m()` give the join of the arguments and do not use summaries or sinks.
* **Summaries do not depend on the caller.** A function has one summary for all of its callers, parametric in its inputs. Values are not tracked, so a call that passes a constant is the same as any other for what the function does. The receiver is one value: if one field of an object is tainted, a method that returns something from `$this` returns taint. A method guessed from its name may be the wrong one.
* **Bounds.** Each one makes the analysis lose precision and not stop.

| Bound | Value | Past it |
| --- | --- | --- |
| Origins per fact and label | 8 | Taint of further origins joins the first item. It is reported under that origin. |
| Fields per cell | 16 | Fields fold into the whole value. |
| Visits per block in the solver | 1000 | The function is counted in `Stats.NotSolved`. The states so far are used. |
| Runs per function | 12 | The last results are kept, and the function is counted in `Stats.NotSettled`. |
| Sinks per input in a summary | 16 | The first 16 by file, line and column are kept. Callers do not see the others. |
| Candidates per method name | 3 | The call is unknown code. |
| Include targets | 16 | The include is not followed. |
| Pieces of an include path | 64 | The rest of the path counts as unknown. |
| Steps in a provenance chain | 40 | The chain stops growing. |
| Steps in a summary trace | 24 | The middle is dropped. |
| Taint kinds in a model | 32 | The model is rejected. |
