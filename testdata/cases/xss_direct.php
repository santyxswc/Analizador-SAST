<?php
// Request data written straight to the response.

echo $_GET['q']; // expect: php/reflected-xss
print $_POST['name']; // expect: php/reflected-xss
echo 'Hello, ' . $_REQUEST['user'] . '!'; // expect: php/reflected-xss
echo "Welcome back, {$_COOKIE['nick']}"; // expect: php/reflected-xss
echo "Page $_GET[page]"; // expect: php/reflected-xss
echo $_GET['a'] ?? 'none'; // expect: php/reflected-xss
echo isset($_GET['tab']) ? $_GET['tab'] : 'home'; // expect: php/reflected-xss
echo ($_POST['filters']['color']); // expect: php/reflected-xss
echo 'first', $_GET['second']; // expect: php/reflected-xss
print('Search: ' . $_GET['term']); // expect: php/reflected-xss
echo <<<HTML
  <p>{$_GET['bio']}</p>
HTML; // the finding is on the line above. expect-above: php/reflected-xss
