// components/upload-zone.tsx
import { useRef, useState } from 'react';

import { useUploadInvoiceMutation } from '@/api/transaction';

const UploadZone = ({ onUploaded }: { onUploaded: (id: number) => void }) => {
    const [upload, { isLoading }] = useUploadInvoiceMutation();
    const [dragging, setDragging] = useState(false);
    const [error, setError] = useState('');
    const ref = useRef<HTMLInputElement>(null);

    const handle = async (file: File | undefined) => {
        if (!file) {
            return;
        }

        if (!file.name.toLowerCase().endsWith('.csv')) {
            setError(
                'That is not a CSV. Export the statement as CSV from Amex.'
            );

            return;
        }

        setError('');

        try {
            // The upload response names it invoice_id, not id.
            const result = await upload(file).unwrap();

            onUploaded(result.invoice_id);
        } catch (error) {
            const detail =
                typeof error === 'object' && error !== null
                    ? (error as { data?: { detail?: string } }).data?.detail
                    : undefined;

            setError(
                detail ??
                    'Upload failed. Check the backend is running and allows this page origin.'
            );
        }
    };

    return (
        <div className="flex flex-col gap-1.5">
            <button
                type="button"
                disabled={isLoading}
                onClick={() => {
                    if (ref.current) {
                        ref.current.value = '';
                        ref.current.click();
                    }
                }}
                onDragOver={(event) => {
                    event.preventDefault();
                    setDragging(true);
                }}
                onDragLeave={() => {
                    setDragging(false);
                }}
                onDrop={(event) => {
                    event.preventDefault();
                    setDragging(false);
                    void handle(event.dataTransfer.files[0]);
                }}
                className={`cursor-pointer rounded-lg border border-dashed px-4 py-5 text-center text-sm transition-colors disabled:cursor-wait ${
                    dragging
                        ? 'border-accent bg-surface2'
                        : 'border-border2 text-muted2 hover:border-muted2 hover:bg-surface2'
                }`}
            >
                {isLoading ? 'Reading statement…' : 'Drop a statement CSV'}
            </button>
            <input
                ref={ref}
                type="file"
                accept=".csv,text/csv"
                className="hidden"
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = '';
                    void handle(file);
                }}
            />
            {error && <div className="text-xs text-danger">{error}</div>}
        </div>
    );
};

export default UploadZone;
