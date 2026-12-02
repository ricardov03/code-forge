<?php
require_once __DIR__.'/../../scripts/code-forge/money-migrations.php';

// Foundations extends the vocabulary for the project's monetary fields.
test('direct money column declarations use bigint minor units and currency', function () {
    expect(cfMoneyMigrationErrors(database_path('migrations')))->toBe([]);
})->group('arch');
