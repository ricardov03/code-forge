<?php
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
$raw = config('sanctum.expiration');
$minutes = (is_int($raw) || is_string($raw)) ? filter_var($raw, FILTER_VALIDATE_INT) : false;
if ($minutes === false || $minutes <= 0 || $minutes > 129600) {
    fwrite(STDERR, "Sanctum tokens need a positive expiry of at most 90 days (129600 minutes)\n");
    exit(1);
}
exit(0);
