<?php
// Strings, operators and assignments.

$name = 'O\'Brien \\ x';
$greeting = "Hello $name, {$user['first']} $user[last] {$obj->prop} $obj->prop \x41\n";
$sql = 'SELECT * FROM t WHERE a = ' . $a . ' AND b = ' . $b . ' LIMIT 1';
$doc = <<<EOT
Dear $name,
total: {$order->total()}
EOT;
$raw = <<<'EOT'
no $interpolation here
EOT;
$out = `ls -l $dir`;

$n = 1;
$n += 2;
$s .= 'more';
$n++;
$m = --$n;
$old = $n++;
$z ??= 'default';

[$first, , $third] = $list;
['id' => $id, 'tags' => [$tag0]] = $record;
list($p, list($q)) = $pair;

$t = $cond ? 'yes' : 'no';
$u = $maybe ?: 'fallback';
$v = $input['k'] ?? $default ?? 'none';
$w = $a && $b || !$c;
$i = (int) $input['n'];
$is = $obj instanceof Foo;
$copy = clone $obj;
$printed = print 'x';
$cmp = $a <=> $b;
$neg = -$n;
$up = $text |> strtoupper(...);
$inc = include 'config.php';
require_once __DIR__ . '/bootstrap.php';
