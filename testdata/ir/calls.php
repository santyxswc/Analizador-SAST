<?php
namespace App\Services;

use App\Models\User;
use App\Support\{Str, Arr as A};
use function App\Support\escape;

// Functions, methods, static calls and object creation.

strlen($s);
\strlen($s);
escape($s);
namespace\local($s);
Str\helper($s);
$fn($s);
'trim'($s);
[$obj, 'method']($s);

$obj->run($a, $b);
$obj?->maybe();
$obj->$method($a);
$obj->chained()->again(1)->prop;
User::find($id);
A::get($arr, 'k');
static::create();
parent::boot();
$class::make();
User::{$name}();

$u = new User($id);
$d = new \DateTime();
$dyn = new $class($a);
$anon = new class($a) extends Base implements Shape {
    public function area() { return 1; }
};

named(first: 1, second: $b);
spread(...$args);
$callable = strlen(...);
$bound = $obj->method(...);

isset($a, $b['k']);
empty($a);
eval($code);
$vars = compact('a', 'b');
$more = compact($names);
extract($_POST);
$a or die('stop');
exit(1);
