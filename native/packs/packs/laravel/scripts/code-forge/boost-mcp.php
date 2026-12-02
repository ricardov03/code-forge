<?php
$body = is_file('.mcp.json') ? file_get_contents('.mcp.json') : '';
$config = json_decode($body, true);
foreach (($config['mcpServers'] ?? []) as $server) {
    if (is_array($server) && basename($server['command'] ?? '') === 'php'
        && ($server['args'] ?? []) === ['artisan', 'boost:mcp']) {
        exit(0);
    }
}
fwrite(STDERR, "Boost MCP must be registered in .mcp.json as php artisan boost:mcp\n");
exit(1);
