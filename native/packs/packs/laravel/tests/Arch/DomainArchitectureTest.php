<?php
use Illuminate\Foundation\Http\FormRequest;
use Lorisleiva\Actions\Concerns\AsAction;

arch('validation belongs in DTOs, never Form Requests')
    ->expect('App')->not->toExtend(FormRequest::class)->group('arch');

arch('domain actions use the shared Action contract')
    ->expect('App\Actions')->toUseTrait(AsAction::class)->group('arch');

// Review enforces that controllers delegate domain logic to these actions.
