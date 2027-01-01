import { createFileRoute } from "@tanstack/react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { newSubmissionId, sampleMutations, testResultMutations } from "@/lib/intake/mutations.ts";
import { sampleQueries } from "@/lib/intake/queries.ts";
import { useTestResultOutcomes } from "@/lib/intake/streams.ts";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectItem,
  SelectContent,
} from "@/components/ui/select.tsx";
import { useState, useCallback } from "react";
import { rowState, testKey } from "./-rowState.ts";
import { productQueries } from "@/lib/configuration/queries.ts";
import { ProductTestConfiguration } from "@/lib/configuration/types.ts";
import { Sample, SubmitTestResultInput, TestResultOutcome } from "@/lib/intake/types.ts";
import { Button } from "@/components/ui/button.tsx";
import { sessionQueries } from "@/lib/auth/queries.ts";
import { hasPermission } from "@/lib/permissions.ts";
import { VoidSample } from "./-VoidSample.tsx";

export const Route = createFileRoute("/testing/samples/$serialNumber/edit")({
  component: EditSampleRoute,
});

function EditSampleRoute() {
  const { serialNumber } = Route.useParams();
  return <EditSample key={serialNumber} serialNumber={serialNumber} />;
}

const statusStyles = {
  accepted: "bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100",
  pending: "bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-100",
  rejected: "bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-100",
  failed: "bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-100",
};

const statusLabels = { accepted: "Accepted", pending: "Pending", rejected: "Rejected", failed: "Failed" };

function StatusBadge({ status }: { status: keyof typeof statusStyles }) {
  return (
    <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${statusStyles[status]}`}>
      {statusLabels[status]}
    </span>
  );
}

function testLabel(configurations: ProductTestConfiguration[], outcome: TestResultOutcome) {
  const name = configurations.find(c => c.test.canonicalTestName === outcome.canonicalTestName)?.test.testName
    ?? outcome.canonicalTestName;
  return outcome.modifiers.length > 0 ? `${name} (${outcome.modifiers.join(", ")})` : name;
}

function EditSample({ serialNumber }: { serialNumber: string }) {

  const { data: sample } = useQuery(sampleQueries.sample(serialNumber));
  const { data: product } = useQuery({
    ...productQueries.product(sample?.partNumber ?? ""),
    enabled: !!sample?.partNumber,
  });
  const [status, setStatus] = useState<string | null>(sample?.status ?? null);
  const queryClient = useQueryClient();
  const { data: session } = useQuery(sessionQueries.current());
  const canSubmit = hasPermission(session, "submitTestResult");
  const voided = sample?.status === "INVALIDATED";
  const changeStatus = useMutation({
    ...sampleMutations.changeStatus(),
    onSuccess: updated => {
      queryClient.setQueryData(sampleQueries.sample(serialNumber).queryKey, (old: Sample | undefined) => old && {...old, status: updated.status})
      queryClient.invalidateQueries({queryKey: sampleQueries.all().queryKey})
      setStatus(null)
    },
  });
  const [pending, setPending] = useState<SubmitTestResultInput[]>([]);
  const refreshResults = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: sampleQueries.sample(serialNumber).queryKey });
  }, [queryClient, serialNumber]);
  const { outcomes, connected } = useTestResultOutcomes(serialNumber, refreshResults, canSubmit);
  const { mutate: submitTestResult, error: submitError } = useMutation({
    ...testResultMutations.submit(),
    // The request itself failed, so no outcome will arrive.
    onError: (_, variables) =>
      setPending(current => current.filter(p => p.submissionId !== variables.submissionId)),
  });

  const configurations = (product?.productTestConfigurations ?? [])
    .filter(configuration => configuration.isActive && configuration.test.isActive)
    .sort((a, b) => a.productTestSequence - b.productTestSequence);
  const results = sample?.testResults ?? [];

  return (
    <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-6">
      <h1 className="text-2xl font-bold text-gray-900 dark:text-white mb-4">
        Edit Sample: {serialNumber}
      </h1>
      <div className="bg-white dark:bg-gray-800 rounded-md p-8 border border-gray-200 dark:border-gray-700 text-gray-600 dark:text-gray-400">
        <form className="space-y-6" onSubmit={e => { e.preventDefault(); if (status && status !== sample?.status) changeStatus.mutate({serialNumber, status}) }}>
          <FieldGroup className="grid  grid-cols-2">
            <Field>
              <FieldLabel htmlFor="partNumber">Part #</FieldLabel>
              <Input
                id="partNumber"
                type="text"
                value={sample?.partNumber ?? ""}
                readOnly
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="status">Status</FieldLabel>
              <Select
                id="status"
                value={status ?? sample?.status ?? ""}
                onValueChange={setStatus}
                disabled={sample?.status === "ARCHIVED" || sample?.status === "INVALIDATED"}
              >
                <SelectTrigger>
                  <SelectValue placeholder="Select a status" />
                </SelectTrigger>
                <SelectContent>
                  {sample && <SelectItem value={sample.status}>{sample.status}</SelectItem>}
                  {sample?.status === "TESTING" && <SelectItem value="COMPLETED">COMPLETED</SelectItem>}
                  {sample?.status === "COMPLETED" && <SelectItem value="TESTING">TESTING</SelectItem>}
                  {sample?.status === "COMPLETED" && <SelectItem value="ARCHIVED">ARCHIVED</SelectItem>}
                </SelectContent>
              </Select>
            </Field>
          </FieldGroup>
          {sample?.metadata && Object.keys(sample.metadata).length > 0 && (
            <dl aria-label="Sample metadata" className="flex flex-wrap gap-x-8 gap-y-2">
              {Object.entries(sample.metadata).map(([name, value]) => (
                <div key={name}>
                  <dt className="text-sm font-medium">{name}</dt>
                  <dd className="text-gray-900 dark:text-white">{String(value)}</dd>
                </div>
              ))}
            </dl>
          )}
          {(sample?.status === "TESTING" || sample?.status === "COMPLETED") && <Button type="submit" disabled={!status || status === sample?.status || changeStatus.isPending}>Update status</Button>}
          {changeStatus.error && <p role="alert" className="text-red-600">{changeStatus.error.message}</p>}
        </form>
      </div>
      {sample?.integrity && sample.integrity !== "verified" && (
        <p role="alert" className="mt-4 text-red-600">
          This sample failed its integrity check. It cannot be changed or receive results.
        </p>
      )}
      {sample?.status === "TESTING" && hasPermission(session, "voidSamples") && (
        <VoidSample serialNumber={serialNumber} onVoided={() => setStatus(null)} />
      )}
      {voided && (
        <div role="status" className="mt-6 rounded-md border border-red-200 dark:border-red-900 p-4 text-gray-900 dark:text-white">
          <p className="font-semibold">This sample was voided. Its results are not in use.</p>
          <p className="text-sm">
            {sample.voidReason}, by {sample.voidedBy}
            {sample.voidedAt && <> on {new Date(sample.voidedAt).toLocaleString()}</>}
          </p>
          {sample.voidComment && <p className="text-sm">{sample.voidComment}</p>}
        </div>
      )}
      {!voided && <div className="mt-8 grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem] lg:items-start">
      <div className="space-y-4">
        {submitError && <p role="alert" className="text-red-600">{submitError.message}</p>}
        {sample && configurations.map((test) => {
          const modifiers = test.specificModifiers ?? [];
          const key = testKey(test.test.canonicalTestName, modifiers);
          const state = rowState(key, results, pending, outcomes);
          // A stored result keeps the specification it was recorded with.
          const specification = state.status === "accepted" && state.stored ? state.stored : test;
          const value = state.status === "accepted" || state.status === "pending" ? state.testResult : null;
          const locked = !canSubmit || sample.status !== "TESTING" || value !== null;
          return (
            <div
              key={test.productTestSequence}
              className="bg-white dark:bg-gray-800 rounded-md p-4 border border-gray-200 dark:border-gray-700"
            >
              <form
                className="grid grid-cols-1 md:grid-cols-12 gap-4 items-center"
                onSubmit={(e) => {
                  e.preventDefault();
                  const entered = new FormData(e.currentTarget).get("testResult");
                  if (entered === null || entered === "") return;
                  const submission = {
                    submissionId: newSubmissionId(),
                    serialNumber: sample.serialNumber,
                    canonicalTestName: test.test.canonicalTestName,
                    modifiers,
                    testResult: Number(entered),
                  };
                  setPending(current => [...current, submission]);
                  submitTestResult(submission);
                }}
              >
                <div className="md:col-span-5 min-w-0">
                  <div className="font-semibold text-gray-900 dark:text-white">
                    {test.test.testName}
                    {modifiers.length > 0 && (
                      <span className="text-sm font-normal text-gray-500 dark:text-gray-400 ml-2">
                        ({modifiers.join(", ")})
                      </span>
                    )}
                    {state.status !== "empty" && (
                      <a href="#submission-results" className="ml-2 align-middle">
                        <StatusBadge status={state.status} />
                      </a>
                    )}
                  </div>
                  <div className="text-sm text-gray-500 dark:text-gray-400 whitespace-nowrap">
                    <span className="font-medium mr-1">Range:</span>
                    {specification.minValue?.toFixed(specification.decimalPlaces) ?? "N/A"} -{" "}
                    {specification.maxValue?.toFixed(specification.decimalPlaces) ?? "N/A"}{" "}
                    {specification.unit}
                  </div>
                  {state.status === "accepted" && state.stored && state.stored.integrity !== "verified" && (
                    <p role="alert" className="text-sm text-red-600">
                      This stored result failed its integrity check.
                    </p>
                  )}
                </div>
                <div className="md:col-span-3">
                  <Input
                    key={value ?? "entry"}
                    type="number"
                    placeholder="Result"
                    name="testResult"
                    defaultValue={value ?? ""}
                    step={
                      specification.decimalPlaces > 0
                        ? 1 / Math.pow(10, specification.decimalPlaces)
                        : "1"
                    }
                    className="h-9 w-full"
                    disabled={locked}
                  />
                </div>
                <div className="md:col-span-2">
                  <span className="text-sm text-gray-500 dark:text-gray-400 truncate block">
                    {specification.unit}
                  </span>
                </div>
                <Button
                  type="submit"
                  size="sm"
                  className="w-full md:w-auto md:col-span-2 md:justify-self-end"
                  disabled={locked}
                >
                  Submit
                </Button>
              </form>
            </div>
          );
        })}
      </div>
      {canSubmit && <aside
        id="submission-results"
        aria-labelledby="submission-results-title"
        className="bg-white dark:bg-gray-800 rounded-md p-4 border border-gray-200 dark:border-gray-700 lg:sticky lg:top-4"
      >
        <h2 id="submission-results-title" className="font-semibold text-gray-900 dark:text-white">
          Submission results
        </h2>
        {!connected && <p role="status" className="mt-2 text-sm text-amber-700">Reconnecting…</p>}
        {submitError && <p role="alert" className="mt-2 text-sm text-red-600">{submitError.message}</p>}
        {outcomes.length === 0 && <p className="mt-2 text-sm text-gray-500">No results yet.</p>}
        <ul aria-live="polite" className="mt-2 divide-y divide-gray-200 dark:divide-gray-700">
          {[...outcomes].reverse().map(outcome => (
            <li key={outcome.submissionId} className="py-2 text-sm">
              <div className="flex items-start justify-between gap-2">
                <span className="text-gray-900 dark:text-white">
                  {testLabel(configurations, outcome)}: {outcome.testResult}
                </span>
                <StatusBadge status={outcome.status} />
              </div>
              {outcome.reason && <p className="text-red-600">{outcome.reason}</p>}
              <time className="text-xs text-gray-500" dateTime={outcome.occurredAt}>
                {new Date(outcome.occurredAt).toLocaleString()}
              </time>
            </li>
          ))}
        </ul>
      </aside>}
      </div>}
    </div>
  );
}
