<?php
// Nothing here is reported by the syntactic rule.

echo htmlspecialchars($_GET['q'], ENT_QUOTES, 'UTF-8');
echo (int) $_GET['id'];
echo intval($_GET['id']);
echo $_GET['a'] + 1;
echo count($_POST);
echo 'static text';
echo $_SERVER['REQUEST_TIME'];
echo $_GET['debug'] ? 'on' : 'off';

$q = $_GET['q']; // a flow through a variable needs the taint engine
echo $q;

if ($_GET['mode'] === 'x') {
    echo 'mode x';
}
