import examples from '../api/queryExamples.json'
import type { Operation } from '../api/requests'

type Example = { operation: Operation; title: string; args: object }

export const queryExamples = examples as Example[] // the Go tests run every one

export function exampleText(operation: Operation): string {
  return JSON.stringify(
    queryExamples.find((e) => e.operation === operation)?.args,
  )
}
