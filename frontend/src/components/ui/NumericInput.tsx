import { AppNumericInput, type AppNumericInputRequiredProps } from '@gewuyou/gkit-ui'

export type NumericInputProps = Omit<AppNumericInputRequiredProps, 'allowEmpty'>

/**
 * Controlled numeric `<Input>` delegating to `@gewuyou/gkit-ui`'s `AppNumericInput`
 * while preserving the non-nullable `NumericInputProps` contract across MergeRail forms.
 */
export function NumericInput(props: NumericInputProps) {
  return <AppNumericInput {...props} allowEmpty={false} />
}
