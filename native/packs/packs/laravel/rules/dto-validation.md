# DTO contracts
Use spatie/laravel-data DTOs for request validation and response contracts.
Do not add Form Request subclasses. Keep constraints in the DTO.
Generate TypeScript from DTOs; configure the transformer v3 provider explicitly.
Write its canonical output to resources/js/types/generated.d.ts.
Run types:transform; commit generated output; the drift check must pass.
