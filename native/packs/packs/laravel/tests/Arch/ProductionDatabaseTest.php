<?php
use Illuminate\Support\Facades\DB;

test('money and lock tests run on the production database engine', function () {
    $production = getenv('CODE_FORGE_PRODUCTION_DB_ENGINE');
    expect($production)->not->toBeFalse()->not->toBe('');
    expect(DB::connection()->getDriverName())->toBe($production);
    expect(DB::connection()->getDriverName())->not->toBe('sqlite');
})->group('arch');
