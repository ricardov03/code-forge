<?php
// Starter guard for literal Schema::create/table closures and direct Blueprint
// calls. Foundations extends the vocabulary and checks raw SQL/dynamic schemas.
function cfMoneyBlueprintBlocks(string $source, string $fallback): array
{
    $pattern = '/Schema::(?:create|table)\s*\(\s*([\'"])([^\'"]+)\1\s*,\s*(?:static\s+)?function\s*\([^)]*\)\s*(?:use\s*\([^)]*\)\s*)?(?::[^\{]+)?\{/';
    preg_match_all($pattern, $source, $matches, PREG_SET_ORDER | PREG_OFFSET_CAPTURE);
    if (!$matches) { return [[$fallback, $source]]; }
    $blocks = [];
    foreach ($matches as $match) {
        $start = $match[0][1] + strlen($match[0][0]) - 1;
        $depth = 0;
        $body = '';
        foreach (token_get_all('<?php '.substr($source, $start)) as $token) {
            if (is_array($token) && $token[0] === T_OPEN_TAG) { continue; }
            $text = is_array($token) ? $token[1] : $token;
            $body .= $text;
            if ($token === '{') { $depth++; }
            if ($token === '}' && --$depth === 0) { break; }
        }
        $blocks[] = [$match[2][0], $body];
    }
    return $blocks;
}

function cfMoneyMigrationErrors(string $directory, array $fields = ['amount', 'price', 'total', 'balance', 'cost', 'fee', 'salary']): array
{
    if (!is_dir($directory)) { return ["Missing migrations directory: $directory"]; }
    $errors = [];
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($directory, FilesystemIterator::SKIP_DOTS));
    $tables = [];
    $declarations = [];
    $types = ['biginteger', 'unsignedbiginteger', 'integer', 'unsignedinteger', 'smallinteger',
        'unsignedsmallinteger', 'tinyinteger', 'unsignedtinyinteger', 'mediuminteger',
        'unsignedmediuminteger', 'float', 'double', 'decimal', 'unsigneddecimal', 'string', 'char'];
    foreach ($files as $file) {
        if (!$file->isFile() || $file->getExtension() !== 'php') { continue; }
        $filename = $file->getPathname();
        $body = file_get_contents($filename);
        if ($body === false) { $errors[] = "Cannot read $filename"; continue; }
        $source = '';
        foreach (token_get_all($body) as $token) {
            if (is_array($token)) {
                if (!in_array($token[0], [T_COMMENT, T_DOC_COMMENT], true)) { $source .= $token[1]; }
            } else { $source .= $token; }
        }
        foreach (cfMoneyBlueprintBlocks($source, '@'.$filename) as [$table, $block]) {
            preg_match_all('/->(\w+)\s*\(\s*([\'"])([^\'"]+)\2/', $block, $calls, PREG_SET_ORDER);
            foreach ($calls as $call) {
                $method = strtolower($call[1]);
                if (!in_array($method, $types, true)) { continue; }
                $name = $call[3];
                $tables[$table][$name][] = $method;
                $declarations[] = [$filename, $table, $name, $method];
            }
        }
    }
    foreach ($declarations as [$filename, $table, $name, $type]) {
        $stem = str_ends_with($name, '_minor') ? substr($name, 0, -6) : $name;
        $parts = explode('_', $stem);
        if (!in_array(end($parts), $fields, true)) { continue; }
        if (!str_ends_with($name, '_minor') || !in_array($type, ['biginteger', 'unsignedbiginteger'], true)) {
            $errors[] = "$filename: $table.$name must use bigint *_minor";
        }
        $currency = $stem.'_currency';
        if (!array_intersect($tables[$table][$currency] ?? [], ['string', 'char'])) {
            $errors[] = "$filename: $table.$name needs $currency";
        }
    }
    sort($errors);
    return $errors;
}
