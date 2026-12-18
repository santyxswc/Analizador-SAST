<?php
// Storage locations: access paths, references, globals and statics.

$a['x']['y'] = 1;
$a[] = 2;
$a[$k][] = 3;
$o->p = 4;
$o->p->q['r'] = 5;
$o->$dynamic = 6;
$o->{'computed' . $n} = 7;
Config::$items['key'] = 8;
self::$count = 9;
$class::$shared = 10;
make()['k'] = 11;
make()->field = 12;

$read = $a['x']['y'] . $o->p->q . Config::$items['key'] . make()['k'];

$alias = &$a['x'];
$ref = &$o->p;
$fresh = &create();

$$name = 13;
${'prefix_' . $name} = 14;
$value = $$name . ${'prefix_' . $name};

function counters() {
    global $total, $log;
    static $calls = 0, $cache;
    $calls++;
    unset($cache['old'], $log);
    return $GLOBALS['total'] + $calls;
}
