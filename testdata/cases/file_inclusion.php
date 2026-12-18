<?php
// File inclusion: request data decides which PHP file include or require runs.

// case: include of a raw parameter
include $_GET['page']; // expect: php/file-inclusion

// case: include with a directory prefix and suffix
$page = $_GET['page'];
include 'pages/' . $page . '.php'; // expect: php/file-inclusion

// case: include_once with an interpolated value
$lang = $_COOKIE['lang'];
include_once "lang/$lang/messages.php"; // expect: php/file-inclusion

// case: require with parentheses
require($_POST['module']); // expect: php/file-inclusion

// case: require_once with __DIR__
require_once __DIR__ . '/plugins/' . $_REQUEST['plugin'] . '.php'; // expect: php/file-inclusion

// case: html escaping does not protect an include
$tpl = htmlspecialchars($_GET['tpl']);
include 'templates/' . $tpl; // expect: php/file-inclusion

// case: value from a branch
if (isset($_GET['theme'])) {
    $theme = $_GET['theme'];
} else {
    $theme = 'default';
}
include "themes/$theme/header.php"; // expect: php/file-inclusion

// case: shell escaping does not protect an include
$mod = escapeshellarg($_GET['mod']);
require 'modules/' . $mod; // expect: php/file-inclusion

// case: user function that includes its parameter
function load_view($name) {
    include 'views/' . $name . '.php'; // expect: php/file-inclusion
}
load_view($_GET['view']);

// case: method that requires its parameter
class Loader {
    public function load($file) {
        require_once $file; // expect: php/file-inclusion
    }
}
$loader = new Loader();
$loader->load($_POST['file']);

// case: basename
include 'pages/' . basename($_GET['p']) . '.php';

// case: integer cast
$step = (int) $_GET['step'];
include "wizard/step$step.php";

// case: constant path
include 'missing/config-defaults.php';

// case: other array key
$opts = ['view' => 'missing/home.php', 'q' => $_GET['q']];
include $opts['view'];

// case: value overwritten before the sink
$inc = $_GET['inc'];
$inc = 'missing/fallback.php';
require $inc;

// case: basename inside a helper function
function safe_page($name) {
    return 'pages/' . basename($name) . '.php';
}
include safe_page($_GET['name']);

// case: hash of the value
include 'cache/' . md5($_GET['key']) . '.php';
