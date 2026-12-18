<?php
// Request data reaching SQL sinks.

// case: mysqli_query, query is the second argument
mysqli_query($link, "SELECT * FROM users WHERE id = " . $_GET['id']); // expect: php/sql-injection

// case: mysql_query, query is the first argument
mysql_query("DELETE FROM posts WHERE id = " . $_POST['id']); // expect: php/sql-injection

// case: pg_query two argument form
pg_query($conn, "SELECT * FROM t WHERE name = '" . $_GET['n'] . "'"); // expect: php/sql-injection

// case: PDO query through a variable
$id = $_GET['id'];
$pdo->query("SELECT * FROM users WHERE id = " . $id); // expect: php/sql-injection

// case: PDO exec
$name = $_POST['name'];
$pdo->exec("DELETE FROM users WHERE name = '" . $name . "'"); // expect: php/sql-injection

// case: PDO prepare with concatenation is reported
$col = $_GET['sort'];
$stmt = $pdo->prepare("SELECT * FROM users ORDER BY " . $col); // expect: php/sql-injection

// case: mysqli object query
$mysqli->query("SELECT * FROM users WHERE id = " . $_REQUEST['id']); // expect: php/sql-injection

// case: mysqli object prepare with concatenation
$mysqli->prepare("SELECT * FROM users WHERE id = " . $_GET['id']); // expect: php/sql-injection

// case: mysqli multi_query
$mysqli->multi_query("SELECT 1; " . $_POST['extra']); // expect: php/sql-injection

// case: mysqli real_query
$mysqli->real_query("SELECT * FROM t WHERE a = " . $_GET['a']); // expect: php/sql-injection

// case: procedural mysqli_prepare
mysqli_prepare($link, "SELECT * FROM t WHERE a = " . $_GET['a']); // expect: php/sql-injection

// case: procedural mysqli_multi_query
mysqli_multi_query($link, "SELECT 1; " . $_GET['b']); // expect: php/sql-injection

// case: double quoted interpolation
$id = $_GET['id'];
$db->query("SELECT * FROM users WHERE id = $id"); // expect: php/sql-injection

// case: braced array element interpolation
$a = $_POST;
$db->query("SELECT * FROM users WHERE id = {$a['k']}"); // expect: php/sql-injection

// case: heredoc query built in a variable
$term = $_GET['term'];
$sql = <<<SQL
SELECT * FROM items WHERE title = '$term'
SQL;
$db->query($sql); // expect: php/sql-injection

// case: append with .=
$sql = "SELECT * FROM users WHERE 1=1";
$sql .= " AND name = '" . $_GET['name'] . "'";
$db->query($sql); // expect: php/sql-injection

// case: sprintf keeps taint
$sql = sprintf("SELECT * FROM users WHERE id = %s", $_GET['id']);
$db->query($sql); // expect: php/sql-injection

// case: taint stored in an array element
$params = [];
$params['id'] = $_GET['id'];
$db->query("SELECT * FROM users WHERE id = " . $params['id']); // expect: php/sql-injection

// case: taint in an array literal reaches the query only through its own key
$filters = ['a' => 'x', 'b' => $_GET['b']];
$db->query("SELECT * FROM t WHERE a = " . $filters['a']);
$db->query("SELECT * FROM t WHERE b = " . $filters['b']); // expect: php/sql-injection

// case: ternary with a tainted branch
$id = isset($_GET['id']) ? $_GET['id'] : 0;
$db->query("SELECT * FROM users WHERE id = " . $id); // expect: php/sql-injection

// case: null coalescing
$id = $_GET['id'] ?? 1;
$db->query("SELECT * FROM users WHERE id = " . $id); // expect: php/sql-injection

// case: trim and strtolower propagate
$name = strtolower(trim($_POST['name']));
$db->query("SELECT * FROM users WHERE name = '" . $name . "'"); // expect: php/sql-injection

// case: implode of tainted array
$ids = implode(',', $_GET['ids']);
$db->query("SELECT * FROM users WHERE id IN (" . $ids . ")"); // expect: php/sql-injection

// case: html escaping does not protect SQL
$q = htmlspecialchars($_GET['q']);
$db->query("SELECT * FROM t WHERE q = '" . $q . "'"); // expect: php/sql-injection

// case: nested superglobal element
$db->query("SELECT * FROM t WHERE a = " . $_POST['filter']['a']); // expect: php/sql-injection

// case: taint through two variables
$a = $_COOKIE['session'];
$b = $a;
$db->query("SELECT * FROM sessions WHERE token = '" . $b . "'"); // expect: php/sql-injection

// case: concatenation in the middle of a longer query
$db->query("SELECT * FROM t WHERE a = 1 AND b = '" . $_GET['b'] . "' ORDER BY id"); // expect: php/sql-injection
