<?php
// Foundations configures the transformer to write this one canonical contract.
$file = 'resources/js/types/generated.d.ts';
if (!is_file($file)) {
    fwrite(STDERR, "Missing generated DTO TypeScript contract: $file\n");
    exit(1);
}
$before = file_get_contents($file);
if ($before === false) { exit(1); }
$status = 1;
try {
    passthru(escapeshellarg(PHP_BINARY).' artisan typescript:transform', $status);
    $after = is_file($file) ? file_get_contents($file) : false;
} finally {
    if (file_put_contents($file, $before) === false) {
        fwrite(STDERR, "Could not restore generated types after checking\n");
        exit(1);
    }
}
if ($status !== 0 || $after !== $before) {
    fwrite(STDERR, "Generated DTO TypeScript types drifted; regenerate and commit $file\n");
    exit(1);
}
exit(0);
