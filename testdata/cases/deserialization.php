<?php
// Unsafe deserialization: request data passed to a deserializer that can create objects.

// case: unserialize of a cookie
$prefs = unserialize($_COOKIE['prefs']); // expect: php/unsafe-deserialization

// case: unserialize through a variable
$state = $_POST['state'];
$obj = unserialize($state); // expect: php/unsafe-deserialization

// case: unserialize after base64 decoding
$blob = base64_decode($_GET['blob']);
$cart = unserialize($blob); // expect: php/unsafe-deserialization

// case: unserialize after url decoding
$data = unserialize(urldecode($_GET['d'])); // expect: php/unsafe-deserialization

// case: unserialize after trimming
$session = unserialize(trim($_REQUEST['session'])); // expect: php/unsafe-deserialization

// case: yaml_parse
$doc = yaml_parse($_POST['yaml']); // expect: php/unsafe-deserialization

// case: maybe_unserialize
$meta = maybe_unserialize($_GET['meta']); // expect: php/unsafe-deserialization

// case: html escaping does not protect unserialize
$escaped = htmlspecialchars($_GET['e']);
$restored = unserialize($escaped); // expect: php/unsafe-deserialization

// case: the result of unserializing request data stays tainted
$nested = unserialize($_COOKIE['n']); // expect: php/unsafe-deserialization
$inner = unserialize($nested); // expect: php/unsafe-deserialization

// case: user function that unserializes its parameter
function load_state($raw) {
    return unserialize($raw); // expect: php/unsafe-deserialization
}
load_state($_COOKIE['state']);

// case: method that unserializes its parameter
class Cache {
    public function restore($payload) {
        return unserialize($payload); // expect: php/unsafe-deserialization
    }
}
$cache = new Cache();
$cache->restore($_POST['payload']);

// case: json instead of unserialize
$json = json_decode($_COOKIE['prefs'], true);

// case: integer cast
$n = (int) $_GET['n'];
$num = unserialize("i:$n;");

// case: constant string
$defaults = unserialize('a:1:{s:4:"mode";s:4:"full";}');

// case: other array key
$parts = ['stored' => 'b:1;', 'q' => $_GET['q']];
$flag = unserialize($parts['stored']);

// case: value overwritten before the sink
$s = $_COOKIE['s'];
$s = 'a:0:{}';
$empty = unserialize($s);

// case: integer inside a helper function
function to_int($v) {
    return intval($v);
}
$val = unserialize('i:' . to_int($_GET['v']) . ';');

// case: hash of the value
$hashed = unserialize('s:32:"' . md5($_GET['k']) . '";');
