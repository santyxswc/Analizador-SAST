<?php
// Taint kinds: a sanitizer only removes the kind it is meant for.

// case: html escaped value into a SQL sink
$q = htmlspecialchars($_GET['q']);
$db->query("SELECT * FROM t WHERE q = '" . $q . "'"); // expect: php/sql-injection

// case: htmlentities into mysqli_query
$q = htmlentities($_POST['q']);
mysqli_query($link, "SELECT * FROM t WHERE q = '" . $q . "'"); // expect: php/sql-injection

// case: sql escaped value echoed
$n = addslashes($_GET['n']);
echo $n; // expect: php/reflected-xss

// case: mysqli escaped value echoed
$n = mysqli_real_escape_string($link, $_GET['n']);
echo $n; // expect: php/reflected-xss

// case: pdo quote echoed
$n = $pdo->quote($_POST['n']);
print $n; // expect: php/reflected-xss

// case: sanitized for both kinds in sequence
$b = addslashes(htmlspecialchars($_GET['b']));
echo $b;
$db->query("SELECT * FROM t WHERE b = '" . $b . "'");

// case: both escapes applied through two variables
$c = htmlspecialchars($_GET['c']);
$c = addslashes($c);
echo $c;
$db->query("SELECT * FROM t WHERE c = '" . $c . "'");

// case: integer is clean for both kinds
$id = (int) $_GET['id'];
echo $id;
$db->query("SELECT * FROM t WHERE id = " . $id);

// case: one sink per kind from the same value
$v = $_GET['v'];
echo $v; // expect: php/reflected-xss
$db->query("SELECT * FROM t WHERE v = '" . $v . "'"); // expect: php/sql-injection

// case: sanitizer in only one branch, then joined
if (isset($_GET['safe'])) {
    $d = htmlspecialchars($_GET['d']);
} else {
    $d = $_GET['d'];
}
echo $d; // expect: php/reflected-xss

// case: sql sanitizer in one branch, html sink after the join
if (isset($_GET['safe'])) {
    $e = addslashes($_GET['e']);
} else {
    $e = 'fixed';
}
echo $e; // expect: php/reflected-xss

// case: re-tainting after sanitizing
$f = htmlspecialchars($_GET['f']);
$f = $f . $_GET['g'];
echo $f; // expect: php/reflected-xss

// case: re-tainting a sql escaped value
$h = addslashes($_GET['h']);
$h .= $_POST['h2'];
$db->query("SELECT * FROM t WHERE h = '" . $h . "'"); // expect: php/sql-injection

// case: html escaped then html sink stays clean
$i = htmlspecialchars($_GET['i']);
echo "Value: " . $i;

// case: sql escaped then sql sink stays clean
$j = addslashes($_GET['j']);
$db->query("SELECT * FROM t WHERE j = '" . $j . "'");

// case: strip_tags only removes html
$k = strip_tags($_GET['k']);
$db->query("SELECT * FROM t WHERE k = '" . $k . "'"); // expect: php/sql-injection

// case: urlencode only removes html
$l = urlencode($_GET['l']);
$db->query("SELECT * FROM t WHERE l = '" . $l . "'"); // expect: php/sql-injection
