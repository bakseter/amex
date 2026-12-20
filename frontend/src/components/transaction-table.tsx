// components/transaction-table.tsx
import { useMemo, useState } from 'react';

import type { Meta, Transaction } from '@/api/transaction';
import TransactionRow from '@/components/transaction-row';
import { formatNumber } from '@/utils/utils';

const TransactionTable = ({
    transactions,
    isLoading,
    isError,
    meta,
}: {
    transactions: Transaction[];
    isLoading: boolean;
    isError: boolean;
    meta: Meta | undefined;
}) => {
    const [query, setQuery] = useState('');
    const [holder, setHolder] = useState('');

    const persons = meta?.cardholders ?? [];

    // Include categories already used on this invoice as suggestions, without
    // restricting input to them.
    const categoryOptions = useMemo(
        () =>
            Array.from(
                new Set([
                    ...(meta?.categories ?? []),
                    ...transactions.map((transaction) => transaction.category),
                ])
            ).sort((a, b) => a.localeCompare(b)),
        [meta, transactions]
    );

    const visible = useMemo(() => {
        const needle = query.toLowerCase();

        return transactions.filter((transaction) => {
            if (
                needle &&
                !transaction.description.toLowerCase().includes(needle) &&
                !transaction.category.toLowerCase().includes(needle)
            ) {
                return false;
            }

            if (holder && transaction.cardholder !== holder) {
                return false;
            }

            return true;
        });
    }, [transactions, query, holder]);

    const visibleTotal = visible.reduce(
        (sum, transaction) => sum + transaction.amount,
        0
    );

    if (isLoading) {
        return <div className="p-6 text-muted2">Loading transactions…</div>;
    }

    if (isError) {
        return <div className="p-6 text-danger">Could not load transactions.</div>;
    }

    return (
        <div className="flex h-full flex-col overflow-hidden">
            <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border px-5 py-2.5">
                <input
                    placeholder="Search transactions"
                    aria-label="Search transactions"
                    value={query}
                    onChange={(event) => {
                        setQuery(event.target.value);
                    }}
                    className="w-52 rounded-lg border border-border2 px-3 py-1.5 placeholder:text-muted focus:border-accent focus:outline-none"
                />

                <select
                    aria-label="Filter by cardholder"
                    value={holder}
                    onChange={(event) => {
                        setHolder(event.target.value);
                    }}
                    className="cursor-pointer rounded-lg border border-border2 px-2.5 py-1.5 focus:border-accent focus:outline-none"
                >
                    <option value="">All cardholders</option>
                    {persons.map((name) => (
                        <option key={name} value={name}>
                            {name}
                        </option>
                    ))}
                </select>

                <div className="ml-auto text-xs tabular-nums text-muted2">
                    {visible.length === transactions.length
                        ? `${String(transactions.length)} rows`
                        : `${String(visible.length)} of ${String(transactions.length)}`}
                    {' · '}
                    {formatNumber(visibleTotal)}
                </div>
            </div>

            <div className="flex-1 overflow-auto">
                <table className="w-full min-w-[680px] border-collapse text-left">
                    <thead className="sticky top-0 bg-bg text-xs text-muted2">
                        <tr className="border-b border-border">
                            <th className="py-2 pr-3 pl-5 font-medium">Date</th>
                            <th className="py-2 pr-3 font-medium">Merchant</th>
                            <th className="py-2 pr-3 font-medium">Category</th>
                            <th className="py-2 pr-3 font-medium">Owner</th>
                            <th className="py-2 pr-3 text-right font-medium">
                                Amount
                            </th>
                            {persons.map((person) => (
                                <th
                                    key={person}
                                    className="py-2 pr-5 text-right font-medium"
                                >
                                    {person}
                                </th>
                            ))}
                        </tr>
                    </thead>
                    <tbody>
                        {visible.map((transaction) => (
                            <TransactionRow
                                key={transaction.id}
                                transaction={transaction}
                                categories={categoryOptions}
                                persons={persons}
                            />
                        ))}
                    </tbody>
                </table>

                {visible.length === 0 && (
                    <div className="py-16 text-center text-muted2">
                        Nothing matches those filters.
                    </div>
                )}
            </div>
        </div>
    );
};

export default TransactionTable;
