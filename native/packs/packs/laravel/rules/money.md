# Money
Use brick/money for arithmetic; choose rounding explicitly at boundaries.
Persist `*_minor` as bigint integer minor units plus `*_currency` ISO currency.
Never persist float or decimal money; never convert through a binary float.
Format amounts in backend DTOs only. Frontends display the supplied string.
Extend cfMoneyMigrationErrors' monetary field list for this project's domain.
