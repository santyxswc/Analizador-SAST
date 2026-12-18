<?php
// try, catch, finally and throw.

function simple() {
    try {
        $a = risky();
        echo $a;
    } catch (RuntimeException | LogicException $e) {
        echo $e->getMessage();
    } catch (Exception) {
        echo 'other';
    }
    echo 'after';
}

function withFinally($x) {
    try {
        if ($x) {
            return compute($x);
        }
        work();
    } finally {
        cleanup();
    }
    return null;
}

function loopAndFinally($items) {
    foreach ($items as $item) {
        try {
            if ($item) break;
            handle($item);
        } catch (Exception $e) {
            continue;
        } finally {
            release($item);
        }
    }
}

function throwing($x) {
    $y = $x ?? throw new InvalidArgumentException('missing');
    if (!$y) {
        throw new RuntimeException("bad: $y");
    }
    return $y;
}
