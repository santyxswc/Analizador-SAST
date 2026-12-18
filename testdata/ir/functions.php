<?php
namespace App;

// Functions, closures, classes and generators.

function plain(int $a, &$b, string ...$rest): string {
    function nested() { return 1; }
    return $a . $b;
}

$double = fn($x) => $x * $factor;
$nested = fn($x) => fn($y) => $x + $y + $outer;
$counter = function ($step) use (&$total, $limit) {
    $total += $step;
    return $total < $limit;
};
$static = static function () { return 1; };

abstract class Shape implements HasArea, \Countable {
    use Loggable, Cacheable;

    public static int $instances = 0;
    protected $name, $tags = [];

    public function __construct(private string $label, protected readonly int $sides = 3) {
        self::$instances++;
    }

    abstract public function area(): float;

    public static function make(string $label): static {
        return new static($label);
    }

    public function describe() {
        $format = fn() => $this->label . ':' . $this->sides;
        return $format();
    }
}

interface HasArea extends Measurable, Comparable {
    public function area(): float;
}

trait Loggable {
    public function log($message) { echo $message; }
}

enum Suit: string {
    case Hearts = 'h';
    public function label(): string { return ucfirst($this->value); }
}

function generate($items) {
    foreach ($items as $k => $item) {
        $sent = yield $k => $item;
    }
    yield from other();
    yield;
}
