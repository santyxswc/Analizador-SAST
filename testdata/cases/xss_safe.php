<?php
// Flows that must not be reported as reflected XSS.

// case: htmlspecialchars
echo htmlspecialchars($_GET['q']);

// case: htmlspecialchars with flags
echo htmlspecialchars($_GET['q'], ENT_QUOTES, 'UTF-8');

// case: htmlentities
echo htmlentities($_POST['name']);

// case: int cast
echo (int) $_GET['id'];

// case: intval
echo intval($_GET['page']);

// case: float cast
echo (float) $_GET['price'];

// case: sanitized variable
$safe = htmlspecialchars($_GET['s']);
echo $safe;

// case: interpolation of a sanitized value
echo "Hello, $safe";

// case: strip_tags
echo strip_tags($_GET['t']);

// case: urlencode
echo urlencode($_GET['u']);

// case: md5 and base64
echo md5($_GET['m']);
echo base64_encode($_GET['b']);

// case: overwritten before echo
$x = $_GET['x'];
$x = 'constant';
echo $x;

// case: overwritten in all branches
$y = $_GET['y'];
if (rand(0, 1)) {
    $y = 'one';
} else {
    $y = 'two';
}
echo $y;

// case: constant output
echo 'Hello world';

// case: unknown function result
$z = fetch_something();
echo $z;

// case: tainted value never output
$t = $_GET['t'];
log_message($t);

// case: count and strlen
echo count($_GET['items']);
echo strlen($_POST['text']);

// case: sanitizer chained with propagator
echo trim(htmlspecialchars($_GET['q']));

// case: sanitizer applied in loop body before echo
foreach ($_POST['items'] as $item) {
    $clean = htmlspecialchars($item);
    echo $clean;
}

// case: sprintf of sanitized value
printf("Name: %s", htmlspecialchars($_GET['name']));

// case: print_r of a clean value
print_r($config);

// case: exit with a constant
if (rand(0, 1)) {
    exit('done');
}

// case: ternary with sanitized branches
$v = isset($_GET['v']) ? htmlspecialchars($_GET['v']) : 'none';
echo $v;

// case: sanitizer inside concatenation
echo '<a href="?q=' . urlencode($_GET['q']) . '">link</a>';
