<?php
// OS command injection: request data in a command line run by the shell.

// case: system with a concatenated value
$host = $_GET['host'];
system("ping -c 1 " . $host); // expect: php/command-injection

// case: exec with an interpolated value
$file = $_POST['file'];
exec("ls -l $file", $lines); // expect: php/command-injection

// case: passthru with the raw parameter
passthru($_REQUEST['cmd']); // expect: php/command-injection

// case: shell_exec with a value from a cookie
$out = shell_exec('grep ' . $_COOKIE['term'] . ' /var/log/app.log'); // expect: php/command-injection

// case: backtick operator
$dir = $_GET['dir'];
$listing = `ls $dir`; // expect: php/command-injection

// case: popen
$h = popen('tar czf /tmp/out.tgz ' . $_POST['path'], 'r'); // expect: php/command-injection

// case: proc_open with a command string
$p = proc_open('convert ' . $_GET['img'] . ' out.png', [], $pipes); // expect: php/command-injection

// case: pcntl_exec with a tainted program
pcntl_exec($_GET['bin']); // expect: php/command-injection

// case: pcntl_exec with tainted arguments
pcntl_exec('/usr/bin/zip', [$_GET['archive']]); // expect: php/command-injection

// case: html escaping does not protect a command line
$name = htmlspecialchars($_GET['name']);
system('id ' . $name); // expect: php/command-injection

// case: escaped and then joined with raw request data
$arg = escapeshellarg($_GET['a']) . ' ' . $_GET['b'];
exec('cmd ' . $arg); // expect: php/command-injection

// case: user function that runs its parameter
function run_tool($args) {
    return shell_exec('/usr/bin/tool ' . $args); // expect: php/command-injection
}
run_tool($_GET['args']);

// case: method that runs its parameter
class Backup {
    public function dump($db) {
        system("mysqldump $db > /tmp/dump.sql"); // expect: php/command-injection
    }
}
$backup = new Backup();
$backup->dump($_POST['db']);

// case: escapeshellarg
system('ping -c 1 ' . escapeshellarg($_GET['host']));

// case: escapeshellcmd
exec(escapeshellcmd('ls ' . $_GET['dir']));

// case: integer cast
$count = (int) $_GET['count'];
exec("head -n $count /var/log/app.log");

// case: constant command
system('uptime');

// case: other array key
$req = ['cmd' => 'whoami', 'note' => $_GET['note']];
system($req['cmd']);

// case: value overwritten before the sink
$c = $_GET['c'];
$c = 'date';
passthru($c);

// case: escaped inside a helper function
function quoted($value) {
    return escapeshellarg($value);
}
system('ls ' . quoted($_GET['dir']));

// case: the output of a command is not request data
$listing2 = shell_exec('ls ' . escapeshellarg($_GET['d']));
system('echo ' . shell_exec('hostname'));

// case: command output used in a later command
$user = exec('whoami');
exec('groups ' . $user);
