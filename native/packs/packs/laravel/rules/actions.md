# Domain actions
One action represents one domain operation and uses the AsAction trait.
Controllers adapt transport input and delegate domain work to App/Actions.
Do not bury domain transactions or business rules in controllers or Vue views.
Architecture tests enforce the trait; review enforces domain placement.
