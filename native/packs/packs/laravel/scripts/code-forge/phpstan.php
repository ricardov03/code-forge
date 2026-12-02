<?php
// Run from the project root. Baselines are forbidden even through nested includes.
$root = getcwd();
$files = new RecursiveIteratorIterator(new RecursiveCallbackFilterIterator(
    new RecursiveDirectoryIterator($root, FilesystemIterator::SKIP_DOTS),
    fn ($file) => !($file->isLink() && $file->isDir()) && !in_array($file->getFilename(), ['vendor', 'node_modules', '.git'], true)
));
foreach ($files as $file) {
    if ($file->getFilename() === 'phpstan-baseline.neon') {
        fwrite(STDERR, "PHPStan baseline is forbidden: {$file->getPathname()}\n");
        exit(1);
    }
    if (!preg_match('/\.neon(?:\.dist)?$/', $file->getFilename())) {
        continue;
    }
    $body = file_get_contents($file->getPathname());
    if ($body === false) { exit(1); }
    $body = preg_replace('/#.*$/m', '', $body);
    if (stripos($body, 'phpstan-baseline.neon') !== false) {
        fwrite(STDERR, "PHPStan baseline include is forbidden: {$file->getPathname()}\n");
        exit(1);
    }
}
passthru('vendor/bin/phpstan analyse --level=6', $status);
exit($status);
