<!doctype html>
<html>
<body>
  <h1>Results for <?= $_GET['q'] ?></h1> <!-- expect: php/reflected-xss -->
  <p><?= htmlspecialchars($_GET['q'], ENT_QUOTES, 'UTF-8') ?></p>
  <input name="page" value="<?= $_POST['page'] ?? '1' ?>"> <!-- expect: php/reflected-xss -->
  <?php echo $_COOKIE['theme']; ?> <!-- expect: php/reflected-xss -->
</body>
</html>
