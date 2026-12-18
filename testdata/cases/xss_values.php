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
