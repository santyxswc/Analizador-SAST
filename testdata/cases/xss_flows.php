<?php
// Request data reaching HTML output through different control flow.

// case: through a variable
$q = $_GET['q'];
echo $q; // expect: php/reflected-xss

// case: through an array element
$data = [];
$data['name'] = $_POST['name'];
echo $data['name']; // expect: php/reflected-xss

// case: array literal element
$row = ['title' => $_GET['t'], 'n' => 1];
echo $row['n'];
echo $row['title']; // expect: php/reflected-xss

// case: if branch only
$x = 'safe';
if (isset($_GET['x'])) {
    $x = $_GET['x'];
}
echo $x; // expect: php/reflected-xss

// case: if else, one branch tainted
if (rand(0, 1)) {
    $y = 'a';
} else {
    $y = $_GET['y'];
}
echo $y; // expect: php/reflected-xss

// case: taint inside the branch
if (isset($_GET['z'])) {
    echo $_GET['z']; // expect: php/reflected-xss
}

// case: switch
switch ($mode) {
    case 'a':
        $v = $_GET['a'];
        break;
    default:
        $v = 'none';
}
echo $v; // expect: php/reflected-xss

// case: while loop assigns taint
$i = 0;
while ($i < 3) {
    $w = $_GET['w'];
    $i++;
}
echo $w; // expect: php/reflected-xss

// case: taint reaches the next iteration
$prev = 'start';
for ($i = 0; $i < 3; $i++) {
    echo $prev; // expect: php/reflected-xss
    $prev = $_GET['p'];
}

// case: foreach over a tainted array
foreach ($_POST['items'] as $item) {
    echo $item; // expect: php/reflected-xss
}

// case: do while
do {
    $d = $_COOKIE['d'];
} while (false);
echo $d; // expect: php/reflected-xss

// case: match expression
$m = match ($kind) {
    'a' => $_GET['a'],
    default => 'none',
};
echo $m; // expect: php/reflected-xss

// case: try catch finally
try {
    $t = $_GET['t'];
    risky();
} catch (Exception $e) {
    $t = 'error';
} finally {
    echo $t; // expect: php/reflected-xss
}

// case: nested ternaries
$n = isset($_GET['a']) ? 'one' : (isset($_GET['b']) ? $_GET['b'] : 'two');
echo $n; // expect: php/reflected-xss

// case: null coalescing assignment
$c = null;
$c ??= $_GET['c'];
echo $c; // expect: php/reflected-xss

// case: short circuit or
$s = $_GET['s'] ?: 'default';
echo $s; // expect: php/reflected-xss

// case: printf
printf("Hello %s", $_GET['name']); // expect: php/reflected-xss

// case: printf with tainted format
printf($_GET['fmt']); // expect: php/reflected-xss

// case: print
print $_POST['msg']; // expect: php/reflected-xss

// case: print_r of a request value
print_r($_GET['dump']); // expect: php/reflected-xss

// case: exit with a message
if (rand(0, 1)) {
    exit($_GET['msg']); // expect: php/reflected-xss
}

// case: die with a message
if (rand(0, 1)) {
    die("Error: " . $_GET['err']); // expect: php/reflected-xss
}

// case: interpolation and several operands
$u = $_GET['u'];
echo "User: $u", ' and ', $_GET['v']; // expect: php/reflected-xss

// case: sanitizer for SQL does not help HTML
$e = addslashes($_GET['e']);
echo $e; // expect: php/reflected-xss

// case: propagators
$p = ucfirst(strtolower(trim($_GET['p'])));
echo $p; // expect: php/reflected-xss

// case: sprintf result echoed
echo sprintf('<b>%s</b>', $_GET['b']); // expect: php/reflected-xss

// case: heredoc
echo <<<HTML
<p>{$_GET['bio']}</p>
HTML; // placeholder line for the heredoc finding. expect-above: php/reflected-xss

// case: two sinks on separate statements
$both = $_GET['both'];
echo $both; // expect: php/reflected-xss
print $both; // expect: php/reflected-xss
