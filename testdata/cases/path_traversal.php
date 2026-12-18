<?php
// Path traversal: request data used as a file or directory path.

// case: file_get_contents with a directory prefix
$name = $_GET['file'];
$data = file_get_contents('/var/www/uploads/' . $name); // expect: php/path-traversal

// case: readfile of a raw parameter
readfile($_GET['doc']); // expect: php/path-traversal

// case: fopen with an interpolated path
$h = fopen("/srv/reports/{$_POST['report']}.csv", 'r'); // expect: php/path-traversal

// case: file_put_contents writes to a chosen path
file_put_contents('logs/' . $_POST['log'], 'entry'); // expect: php/path-traversal

// case: unlink
unlink('/tmp/cache/' . $_COOKIE['entry']); // expect: php/path-traversal

// case: scandir
$entries = scandir('/srv/files/' . $_GET['dir']); // expect: php/path-traversal

// case: copy with a tainted target
copy('/srv/template.txt', '/srv/out/' . $_POST['target']); // expect: php/path-traversal

// case: rename with a tainted source
rename($_GET['from'], '/srv/archive/old.txt'); // expect: php/path-traversal

// case: move_uploaded_file to a name chosen by the client
move_uploaded_file($_FILES['f']['tmp_name'], 'uploads/' . $_POST['name']); // expect: php/path-traversal

// case: SplFileObject constructor
$obj = new SplFileObject('/data/' . $_GET['csv']); // expect: php/path-traversal

// case: ZipArchive open
$zip = new ZipArchive();
$zip->open('/srv/zips/' . $_GET['zip']); // expect: php/path-traversal

// case: url encoding still allows dots
$enc = urlencode($_GET['e']);
readfile('files/' . $enc); // expect: php/path-traversal

// case: user function that reads its parameter
function read_report($file) {
    return file_get_contents('/srv/reports/' . $file); // expect: php/path-traversal
}
read_report($_GET['r']);

// case: method that deletes its parameter
class Storage {
    public function delete($key) {
        unlink('/srv/storage/' . $key); // expect: php/path-traversal
    }
}
$storage = new Storage();
$storage->delete($_POST['key']);

// case: basename
readfile('/var/www/uploads/' . basename($_GET['file']));

// case: integer cast
$id = (int) $_GET['id'];
$invoice = file_get_contents("/srv/invoices/$id.pdf");

// case: constant path
$cfg = parse_ini_file('/etc/app/config.ini');

// case: other array key
$paths = ['log' => '/var/log/app.log', 'q' => $_GET['q']];
$log = file($paths['log']);

// case: value overwritten before the sink
$target = $_GET['target'];
$target = '/tmp/fixed.txt';
unlink($target);

// case: basename inside a helper function
function upload_path($name) {
    return '/srv/uploads/' . basename($name);
}
$fh = fopen(upload_path($_GET['name']), 'r');

// case: hash as file name
file_put_contents('/srv/cache/' . sha1($_GET['url']), 'x');

// case: data written to a fixed path is not a path
file_put_contents('/srv/notes.txt', $_POST['note']);
