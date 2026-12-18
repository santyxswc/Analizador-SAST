<!doctype html>
<html>
<?php $title = $_GET['title'] ?? 'Home'; ?>
<h1><?= $title ?></h1>
<?php if ($items): ?>
  <ul>
  <?php foreach ($items as $item): ?>
    <li><?= $item['name'], ' ', $item['price'] ?></li>
  <?php endforeach; ?>
  </ul>
<?php else: ?>
  <p>Nothing</p>
<?php endif; ?>
<footer><?php echo date('Y') ?></footer>
</html>
