<?php
// Conditionals, loops, switch, match and jumps.

function conditionals($a, $b) {
    if ($a) {
        echo 'a';
    } elseif ($b && !$a) {
        echo 'b';
    } else {
        echo 'c';
    }
    if ($a || $b) echo 'either';
    echo 'end';
}

function loops($items, $n) {
    while ($n > 0) {
        $n--;
    }
    do {
        $n++;
    } while ($n < 3);
    for ($i = 0, $j = 10; $i < $j; $i++, $j--) {
        if ($i == 5) continue;
        if ($i == 7) break;
        echo $i;
    }
    foreach ($items as $item) {
        foreach ($item as $key => $value) {
            if ($value) continue 2;
            if ($key) break 2;
        }
    }
    foreach ($items as &$ref) {
        $ref = 1;
    }
}

function switches($x) {
    switch ($x) {
        case 1:
            echo 'one';
        case 2:
            echo 'two';
            break;
        default:
            echo 'other';
    }
    return match ($x) {
        1, 2 => 'small',
        3 => 'three',
        default => 'big',
    };
}

function jumps($x) {
    if ($x) {
        return 'early';
    }
    goto done;
    echo 'skipped';
    done:
    echo 'done';
}

function alternative($rows): void {
    if ($rows):
        foreach ($rows as $row):
            echo $row;
        endforeach;
    else:
        echo 'none';
    endif;
}
