<?php
// Flows inside one function, method or closure, and flows that cross a call.
// A finding is reported at the sink, also when the data comes from a caller.

// case: plain function with echo
function show_name() {
    $n = $_GET['name'];
    echo $n; // expect: php/reflected-xss
}

// case: function with a SQL sink
function find_user() {
    global $db;
    $id = $_GET['id'];
    $db->query("SELECT * FROM users WHERE id = " . $id); // expect: php/sql-injection
}

// case: function with a safe flow
function show_safe() {
    echo htmlspecialchars($_GET['q']);
}

// case: parameters are not tainted at this stage
function show_param($value) {
    echo $value;
}

// case: method with source and sink
class Page {
    public function render() {
        $t = $_POST['title'];
        echo "<h1>$t</h1>"; // expect: php/reflected-xss
    }

    // case: method with a SQL sink
    public function load($pdo) {
        $pdo->query("SELECT * FROM pages WHERE slug = '" . $_GET['slug'] . "'"); // expect: php/sql-injection
    }

    // case: static method with a safe flow
    public static function loadSafe($pdo) {
        $id = (int) $_GET['id'];
        $pdo->query("SELECT * FROM pages WHERE id = " . $id);
    }

    // case: property assigned and echoed in one method
    public function props() {
        $this->name = $_GET['name'];
        echo $this->name; // expect: php/reflected-xss
    }

    // case: property overwritten before echo
    public function propsSafe() {
        $this->name = $_GET['name'];
        $this->name = 'fixed';
        echo $this->name;
    }
}

// case: closure with source and sink
$show = function () {
    $m = $_GET['m'];
    echo $m; // expect: php/reflected-xss
};

// case: closure with a safe flow
$safeShow = function () {
    echo htmlspecialchars($_GET['m']);
};

// case: closure with a SQL sink
$run = function ($db) {
    $db->exec("DELETE FROM t WHERE id = " . $_POST['id']); // expect: php/sql-injection
};

// case: function with a branch
function branchy() {
    if (isset($_GET['a'])) {
        $v = $_GET['a'];
    } else {
        $v = 'none';
    }
    echo $v; // expect: php/reflected-xss
}

// case: function with a loop
function looped() {
    $out = '';
    foreach ($_POST['rows'] as $row) {
        $out .= $row;
    }
    echo $out; // expect: php/reflected-xss
}

// case: taint does not leak from one function to another
function leaky() {
    $v = $_GET['v'];
}
function clean() {
    $v = 'constant';
    echo $v;
}

// case: user function that echoes its parameter
function render_value($value) {
    echo $value; // expect: php/reflected-xss
}
render_value($_GET['v']);

// case: user function that runs a query from its parameter
function run_query($db, $sql) {
    $db->query($sql); // expect: php/sql-injection
}
run_query($db, "SELECT * FROM t WHERE a = " . $_GET['a']);

// case: method that echoes its parameter
class Printer {
    public function out($text) {
        echo $text; // expect: php/reflected-xss
    }
}
$printer = new Printer();
$printer->out($_POST['text']);
