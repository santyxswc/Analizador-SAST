<?php
$title = $_GET['title'];
$page = (int) $_GET['page'];
$safeTitle = htmlspecialchars($_GET['title']);
$items = $_POST['items'];
$label = 'Static label';
$sqlEscaped = addslashes($_GET['tag']);
?>
<!doctype html>
<html>
<head>
  <title><?= $title ?></title> <!-- expect: php/reflected-xss -->
</head>
<body>
  <h1><?= $safeTitle ?></h1>
  <p>Page <?= $page ?></p>
  <p><?= $label ?></p>
  <p><?= $sqlEscaped ?></p> <!-- expect: php/reflected-xss -->
  <p><?= $_GET['q'] ?></p> <!-- expect: php/reflected-xss -->
  <p><?= htmlspecialchars($_GET['q']) ?></p>
  <input value="<?= $_POST['v'] ?? '' ?>"> <!-- expect: php/reflected-xss -->
  <?php if ($page > 1): ?>
    <a href="?page=<?= $page - 1 ?>">Previous</a>
  <?php endif; ?>
  <?php if ($title): ?>
    <p>Showing <?= $title ?></p> <!-- expect: php/reflected-xss -->
  <?php else: ?>
    <p>Nothing selected</p>
  <?php endif; ?>
  <ul>
  <?php foreach ($items as $item): ?>
    <li><?= $item ?></li> <!-- expect: php/reflected-xss -->
  <?php endforeach; ?>
  </ul>
  <ul>
  <?php foreach ($items as $item): ?>
    <li><?= htmlspecialchars($item) ?></li>
  <?php endforeach; ?>
  </ul>
  <?php for ($i = 0; $i < 3; $i++): ?>
    <span><?= $i ?></span>
  <?php endfor; ?>
  <?php echo $title; ?> <!-- expect: php/reflected-xss -->
  <?php echo htmlspecialchars($title); ?>
  <?php $title = 'replaced'; ?>
  <footer><?= $title ?></footer>
  <?php $footer = $_COOKIE['footer']; ?>
  <footer><?= $footer ?></footer> <!-- expect: php/reflected-xss -->
  <?php $footer = (int) $footer; ?>
  <footer><?= $footer ?></footer>
</body>
</html>
