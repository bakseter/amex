// components/invoice-row.tsx
import { type Invoice, useDeleteInvoiceMutation } from '@/api/transaction';

const InvoiceRow = ({
    invoice,
    active,
    onSelect,
}: {
    invoice: Invoice;
    active: boolean;
    onSelect: () => void;
}) => {
    const [deleteInvoice, { isLoading }] = useDeleteInvoiceMutation();

    return (
        <div
            className={`group mx-2 flex items-center rounded-lg transition-colors ${
                active ? 'bg-surface2' : 'hover:bg-surface2'
            }`}
        >
            <button
                type="button"
                onClick={onSelect}
                className="min-w-0 flex-1 px-3 py-2 text-left"
            >
                <span className="block truncate">{invoice.filename}</span>
                <span className="block text-xs text-muted2">
                    {invoice.transaction_count} rows ·{' '}
                    {new Date(invoice.uploaded_at).toLocaleDateString('nb-NO')}
                </span>
            </button>
            <button
                type="button"
                disabled={isLoading}
                onClick={() => {
                    if (
                        window.confirm(
                            `Delete ${invoice.filename} and all its transactions?`
                        )
                    ) {
                        void deleteInvoice(invoice.id);
                    }
                }}
                className="mr-2 shrink-0 rounded-md px-1.5 text-muted opacity-0 transition group-hover:opacity-100 hover:text-danger focus-visible:opacity-100 disabled:cursor-wait"
                aria-label={`Delete ${invoice.filename}`}
                title={`Delete ${invoice.filename}`}
            >
                ×
            </button>
        </div>
    );
};

export default InvoiceRow;
