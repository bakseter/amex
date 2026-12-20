// app.tsx
import { useState } from 'react';

import {
    useGetMetaQuery,
    useGetTransactionsQuery,
    useListInvoicesQuery,
} from '@/api/transaction';
import InvoiceRow from '@/components/invoice-row';
import Summary from '@/components/summary';
import TransactionTable from '@/components/transaction-table';
import UploadZone from '@/components/upload-zone';
import { monthLabel } from '@/utils/utils';

const App = () => {
    const { data: invoices = [] } = useListInvoicesQuery();
    const { data: meta } = useGetMetaQuery();
    const [activeId, setActiveId] = useState<number | null>(null);
    const [showInvoices, setShowInvoices] = useState(false);
    const [showSummary, setShowSummary] = useState(false);

    const selectedId = activeId ?? invoices[0]?.id;
    const selected = invoices.find((invoice) => invoice.id === selectedId);

    const {
        data: transactions = [],
        isLoading: transactionsLoading,
        isError: transactionsError,
    } = useGetTransactionsQuery(selectedId ?? 0, {
        skip: selectedId === undefined,
    });

    return (
        <div className="flex h-screen flex-col overflow-hidden bg-bg text-text md:flex-row">
            <aside
                className={`${showInvoices ? 'flex' : 'hidden'} absolute z-10 h-full w-full shrink-0 flex-col overflow-hidden border-r border-border bg-surface md:relative md:flex md:w-64`}
            >
                <div className="p-3">
                    <UploadZone
                        onUploaded={(id) => {
                            setActiveId(id);
                            setShowInvoices(false);
                        }}
                    />
                </div>
                <div className="flex-1 overflow-y-auto pb-2">
                    {invoices.length === 0 ? (
                        <div className="px-5 py-4 text-sm text-muted2">
                            No statements yet. Drop one above to get started.
                        </div>
                    ) : (
                        invoices.map((invoice) => (
                            <InvoiceRow
                                key={invoice.id}
                                invoice={invoice}
                                active={invoice.id === selectedId}
                                onSelect={() => {
                                    setActiveId(invoice.id);
                                    setShowInvoices(false);
                                }}
                            />
                        ))
                    )}
                </div>
            </aside>

            <main className="flex flex-1 flex-col overflow-hidden">
                {selectedId === undefined ? (
                    <div className="flex flex-1 items-center justify-center px-6 text-center text-muted2">
                        Upload an Amex CSV export to see who owes what.
                    </div>
                ) : (
                    <>
                        <header className="flex shrink-0 items-baseline gap-3 border-b border-border px-5 py-3">
                            <button
                                type="button"
                                onClick={() => {
                                    setShowInvoices((show) => !show);
                                }}
                                className="text-sm text-muted2 hover:text-text md:hidden"
                            >
                                {showInvoices ? 'Close' : 'Statements'}
                            </button>
                            <h1 className="text-base font-semibold">
                                {monthLabel(transactions) || selected?.filename}
                            </h1>
                            <span className="truncate text-xs text-muted">
                                {selected?.filename}
                            </span>
                            <button
                                type="button"
                                onClick={() => {
                                    setShowSummary((show) => !show);
                                }}
                                className="ml-auto text-sm text-muted2 hover:text-text lg:hidden"
                            >
                                {showSummary ? 'Close' : 'Summary'}
                            </button>
                        </header>

                        <TransactionTable
                            transactions={transactions}
                            isLoading={transactionsLoading}
                            isError={transactionsError}
                            meta={meta}
                        />
                    </>
                )}
            </main>

            {selectedId !== undefined && (
                <>
                    {showSummary && (
                        <button
                            type="button"
                            aria-label="Close summary"
                            onClick={() => {
                                setShowSummary(false);
                            }}
                            className="fixed inset-0 z-10 bg-black/20 lg:hidden"
                        />
                    )}
                    <aside
                        className={`${showSummary ? 'flex' : 'hidden'} fixed inset-y-0 right-0 z-20 w-72 shrink-0 flex-col overflow-y-auto border-l border-border bg-bg p-5 shadow-xl lg:static lg:z-auto lg:flex lg:w-64 lg:shadow-none`}
                    >
                        <Summary invoiceId={selectedId} />
                    </aside>
                </>
            )}
        </div>
    );
};

export default App;
