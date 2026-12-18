<?php
// Flows that must not be reported as SQL injection.

// case: intval
$id = intval($_GET['id']);
$db->query("SELECT * FROM users WHERE id = " . $id);

// case: int cast
$id = (int) $_GET['id'];
$db->query("SELECT * FROM users WHERE id = $id");

// case: float cast
$price = (float) $_POST['price'];
$db->query("SELECT * FROM items WHERE price < " . $price);

// case: bool cast
$flag = (bool) $_GET['flag'];
$db->query("SELECT * FROM items WHERE active = " . $flag);

// case: floatval
$p = floatval($_GET['p']);
$db->query("SELECT * FROM items WHERE price = " . $p);

// case: mysqli_real_escape_string
$name = mysqli_real_escape_string($link, $_GET['name']);
mysqli_query($link, "SELECT * FROM users WHERE name = '" . $name . "'");

// case: mysqli object escaping
$name = $mysqli->real_escape_string($_POST['name']);
$mysqli->query("SELECT * FROM users WHERE name = '" . $name . "'");

// case: PDO quote
$name = $pdo->quote($_GET['name']);
$pdo->query("SELECT * FROM users WHERE name = " . $name);

// case: addslashes
$name = addslashes($_GET['name']);
$db->query("SELECT * FROM users WHERE name = '" . $name . "'");

// case: pg_escape_string
$name = pg_escape_string($conn, $_GET['name']);
pg_query($conn, "SELECT * FROM users WHERE name = '" . $name . "'");

// case: prepared statement with positional parameter
$stmt = $pdo->prepare("SELECT * FROM users WHERE id = ?");
$stmt->execute([$_GET['id']]);

// case: prepared statement with named parameter
$stmt = $pdo->prepare("SELECT * FROM users WHERE name = :name");
$stmt->execute(['name' => $_POST['name']]);

// case: bindParam
$stmt = $pdo->prepare("SELECT * FROM users WHERE id = :id");
$stmt->bindParam(':id', $_GET['id']);
$stmt->execute();

// case: bindValue
$stmt = $pdo->prepare("SELECT * FROM users WHERE id = :id");
$stmt->bindValue(':id', $_GET['id']);
$stmt->execute();

// case: mysqli bind_param
$stmt = $mysqli->prepare("SELECT * FROM users WHERE id = ?");
$stmt->bind_param('s', $_GET['id']);
$stmt->execute();

// case: overwritten variable
$id = $_GET['id'];
$id = 42;
$db->query("SELECT * FROM users WHERE id = " . $id);

// case: constant query
$db->query("SELECT COUNT(*) FROM users");

// case: constant concatenation
$table = 'users';
$db->query("SELECT * FROM " . $table);

// case: value from an unknown function
$id = get_current_user_id();
$db->query("SELECT * FROM users WHERE id = " . $id);

// case: tainted value only passed to a non sink call
$name = $_GET['name'];
error_log($name);
$db->query("SELECT * FROM users");

// case: tainted value stored but never used in a query
$unused = $_POST['unused'];
$db->query("SELECT 1");

// case: md5 removes taint
$hash = md5($_POST['password']);
$db->query("SELECT * FROM users WHERE pass = '" . $hash . "'");

// case: count of a tainted array
$n = count($_GET['ids']);
$db->query("SELECT * FROM users LIMIT " . $n);

// case: tainted array element overwritten before use
$params = [];
$params['id'] = $_GET['id'];
$params = ['id' => 7];
$db->query("SELECT * FROM users WHERE id = " . $params['id']);

// case: branch overwrites in all paths
if (isset($_GET['x'])) {
    $v = $_GET['x'];
    $v = 1;
} else {
    $v = 2;
}
$db->query("SELECT * FROM t WHERE x = " . $v);

// case: sanitizer chained with propagator
$name = trim(addslashes($_GET['name']));
$db->query("SELECT * FROM users WHERE name = '" . $name . "'");
