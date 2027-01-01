import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { voidReasonQueries } from "@/lib/configuration/queries.ts";
import { sampleMutations } from "@/lib/intake/mutations.ts";
import { sampleKeys } from "@/lib/intake/queries.ts";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select.tsx";

export function VoidSample({ serialNumber, onVoided }: { serialNumber: string; onVoided: () => void }) {
  const queryClient = useQueryClient();
  const [reason, setReason] = useState<string | null>(null);
  const [comment, setComment] = useState("");
  const reasons = useQuery(voidReasonQueries.all());
  const voidSample = useMutation({
    ...sampleMutations.void(),
    onSuccess: () => {
      onVoided();
      // Covers both the list and this sample.
      queryClient.invalidateQueries({ queryKey: sampleKeys.all });
    },
  });

  return (
    <section aria-labelledby="void-sample-title"
      className="mt-6 bg-white dark:bg-gray-800 rounded-md p-8 border border-red-200 dark:border-red-900 text-gray-600 dark:text-gray-400">
      <h2 id="void-sample-title" className="font-semibold text-gray-900 dark:text-white">Void sample</h2>
      <p className="mt-1 text-sm">
        For input errors only. Voiding removes all of this sample's results from use and cannot be undone.
        You cannot void a sample if you submitted any of its results.
      </p>
      <form className="mt-4 flex flex-wrap items-center gap-3" onSubmit={e => {
        e.preventDefault();
        if (!reason || !window.confirm(`Void sample ${serialNumber}? This cannot be undone.`)) return;
        voidSample.mutate({ serialNumber, reason, comment });
      }}>
        <Select value={reason} onValueChange={setReason}>
          <SelectTrigger aria-label="Reason" className="min-w-48">
            <SelectValue placeholder="Select a reason" />
          </SelectTrigger>
          <SelectContent>
            {reasons.data?.map(option => <SelectItem key={option} value={option}>{option}</SelectItem>)}
          </SelectContent>
        </Select>
        <Input aria-label="Comment (optional)" placeholder="Comment (optional)" value={comment}
          onChange={e => setComment(e.target.value)} className="max-w-md" />
        <Button type="submit" variant="destructive" disabled={!reason || voidSample.isPending}>Void sample</Button>
      </form>
      {reasons.error && <p role="alert" className="mt-2 text-red-600">{reasons.error.message}</p>}
      {voidSample.error && <p role="alert" className="mt-2 text-red-600">{voidSample.error.message}</p>}
    </section>
  );
}
