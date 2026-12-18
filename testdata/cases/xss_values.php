<?php
// Values that cannot carry markup, and one flow through a variable.

echo htmlspecialchars($_GET['q'], ENT_QUOTES, 'UTF-8');
echo (int) $_GET['id'];
echo intval($_GET['id']);
echo $_GET['a'] + 1;
echo count($_POST);
echo 'static text';
echo $_SERVER['REQUEST_TIME'];
echo $_GET['debug'] ? 'on' : 'off';

$q = $_GET['q'];
echo $q; // expect: php/reflected-xss

if ($_GET['mode'] === 'x') {
    echo 'mode x';
}

// A finding can be silenced where it is reported, with a reason.
echo $_GET['legacy']; // sink-php:ignore php/reflected-xss -- rendered as text/plain
// sink-php:ignore
echo $_GET['legacy2'];
// A marker for another rule does not cover this one.
echo $_GET['other']; // expect: php/reflected-xss sink-php:ignore php/sql-injection
