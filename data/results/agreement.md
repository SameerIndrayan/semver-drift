Labelled pairs: 40; compared: 40.

| tool says | label breaking | label compatible | total |
|---|---:|---:|---:|
| breaking | 8 | 12 | 20 |
| compatible | 0 | 20 | 20 |
| total | 8 | 32 | 40 |

- Agreement: 28 of 40, 70.0% (95% CI 54.6%-81.9%).
- Cohen's kappa: 0.40.
- Pairs the tool calls breaking that break callers by hand label: 8 of 20, 40.0% (95% CI 21.9%-61.3%).
- Pairs the tool calls compatible that are compatible by hand label: 20 of 20, 100.0% (95% CI 83.9%-100.0%).

Disagreements (12):

| module | pair | step | tool | label | note |
|---|---|---|---|---|---|
| github.com/golang/protobuf | v1.4.1..v1.4.2 | patch | breaking (1) | compatible | proto.Message is the same alias (= protoiface.MessageV1) in both releases. The reported 'changed from type to func' is a tool artefact: with aliases resolved, apidiff matches the type to the function proto.MessageV1. |
| github.com/golang/protobuf | v1.5.1..v1.5.2 | patch | breaking (1) | compatible | jsonpb fix for null values with custom unmarshalers; nothing exported changed. Same false proto.Message 'type to func' report as every golang/protobuf v1.4+ pair. |
| github.com/onsi/ginkgo/v2 | v2.9.7..v2.10.0 | minor | breaking (3) | compatible | Only the version constants changed value (CHANGELOG: new --tags flag for ginkgo generate). Code using GINKGO_VERSION still compiles. |
| github.com/onsi/ginkgo/v2 | v2.23.3..v2.23.4 | patch | breaking (3) | compatible | Version constants changed value; the rest is internal fixes. Nothing a caller references was removed or retyped. |
| github.com/onsi/gomega | v1.4.3..v1.5.0 | minor | breaking (1) | compatible | GOMEGA_VERSION value changed. GomegaAssertion, GomegaAsyncAssertion and GomegaWithT became aliases of new Assertion, AsyncAssertion and WithT (CHANGELOG: remove stuttering), so old names keep working. |
| github.com/onsi/gomega | v1.10.1..v1.10.2 | patch | breaking (1) | compatible | GOMEGA_VERSION value changed; WithT methods reordered and WithT.ExpectWithOffset etc. added. No removal. |
| github.com/robfig/cron/v3 | v3.0.0..v3.0.1 | patch | breaking (1) | compatible | WithParser now takes the ScheduleParser interface instead of the Parser struct; Parser has a value Parse method, so WithParser(cron.NewParser(...)) still compiles. Only storing WithParser in a func(Parser) Option variable would break. |
| github.com/spf13/cobra | v1.8.1..v1.9.0 | minor | breaking (5) | compatible | Introduces named type CompletionFunc for the completion function signature. Function literals and unnamed func values are still assignable, and InitDefaultCompletionCmd(...string) accepts the old zero-argument call. |
| github.com/spf13/cobra | v1.9.0..v1.9.1 | patch | breaking (5) | compatible | CompletionFunc becomes an alias of the same func type; every use still compiles. Reported only because the tool resolves aliases before comparing. |
| google.golang.org/protobuf | v1.21.0..v1.22.0 | minor | breaking (6) | compatible | Methods added to protoreflect descriptor interfaces, which embed an unexported doNotImplement method so no outside type can implement them. protoimpl.WeakFields changed but protoimpl is documented as for generated code only; other changes are constant values. |
| google.golang.org/protobuf | v1.23.0..v1.24.0 | minor | breaking (1) | compatible | Only protoimpl.MaxVersion changed value (23 to 24); additions otherwise. |
| gopkg.in/square/go-jose.v2 | v2.0.0..v2.0.1 | patch | breaking (1) | compatible | Encrypter interface gains Options(); Encrypter values come from NewEncrypter and the package does not expect callers to implement it. Callers using an Encrypter still compile. |
