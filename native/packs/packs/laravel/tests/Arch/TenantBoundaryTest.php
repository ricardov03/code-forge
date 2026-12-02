<?php
// Foundations MUST replace this red stub with real two-tenant model fixtures.
// For each tenant model, prove TenantContext A cannot read/update tenant B rows.
test('every tenant model isolates reads and writes through TenantContext', function () {
    $this->fail('Implement TenantContext and cross-tenant read/write tests for every tenant model.');
})->group('arch');
