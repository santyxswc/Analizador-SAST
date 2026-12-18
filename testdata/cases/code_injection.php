<?php
// Code injection: request data run as PHP code or used as the name of a callable.

// case: eval of a raw parameter
eval($_GET['code']); // expect: php/code-injection

// case: eval of a built string
$expr = $_POST['expr'];
eval('$result = ' . $expr . ';'); // expect: php/code-injection

// case: assert with a string
assert($_GET['check']); // expect: php/code-injection

// case: create_function body
$f = create_function('$x', 'return $x * ' . $_GET['factor'] . ';'); // expect: php/code-injection

// case: create_function argument list
$g = create_function($_POST['params'], 'return 1;'); // expect: php/code-injection

// case: call_user_func with a callable name from the request
$action = $_GET['action'];
call_user_func($action, 'arg'); // expect: php/code-injection

// case: call_user_func_array with a callable name from a cookie
call_user_func_array($_COOKIE['handler'], [1, 2]); // expect: php/code-injection

// case: html escaping does not protect eval
$snippet = htmlspecialchars($_GET['snippet']);
eval($snippet); // expect: php/code-injection

// case: base64 encoding keeps letters, so a function name survives
$name = base64_encode($_GET['n']);
call_user_func($name); // expect: php/code-injection

// case: user function that evaluates its parameter
function calc($formula) {
    return eval('return ' . $formula . ';'); // expect: php/code-injection
}
calc($_GET['formula']);

// case: method that calls a callable by name
class Dispatcher {
    public function dispatch($handler, $args) {
        return call_user_func_array($handler, $args); // expect: php/code-injection
    }
}
$dispatcher = new Dispatcher();
$dispatcher->dispatch($_POST['handler'], []);

// case: request data as an argument, not as the callable
call_user_func('strtoupper', $_GET['text']);

// case: integer cast
$n = (int) $_GET['n'];
eval('$total = ' . $n . ' * 2;');

// case: constant code
eval('$ready = true;');

// case: other array key
$cfg = ['cb' => 'trim', 'value' => $_GET['value']];
call_user_func($cfg['cb'], 'x');

// case: value overwritten before the sink
$cb = $_GET['cb'];
$cb = 'strtolower';
call_user_func($cb, 'ABC');

// case: integer inside a helper function
function as_number($v) {
    return intval($v);
}
eval('$limit = ' . as_number($_GET['limit']) . ';');

// case: hash of the value
assert(md5($_GET['h']));
