<?php
use Brick\Money\Money;

test('money uses exact minor units and explicit currency', function () {
    $sum = Money::ofMinor(10, 'USD')->plus(Money::ofMinor(20, 'USD'));
    expect((string) $sum->getMinorAmount())->toBe('30');
    expect($sum->getCurrency()->getCurrencyCode())->toBe('USD');
})->group('arch');
