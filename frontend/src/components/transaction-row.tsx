// components/transaction-row.tsx
import {
    type Transaction,
    type TransactionPatch,
    usePatchTransactionMutation,
} from '@/api/transaction';
import CategoryInput from '@/components/category-input';
import InlineSelect from '@/components/inline-select';
import { formatNumber, personColor } from '@/utils/utils';

const SHARED = '__shared__';

const TransactionRow = ({
    transaction,
    categories,
    persons,
}: {
    transaction: Transaction;
    categories: string[];
    persons: string[];
}) => {
    const [patch, { isLoading, isError }] = usePatchTransactionMutation();

    const update = (fields: TransactionPatch) => {
        void patch({
            invoiceId: transaction.invoice_id,
            id: transaction.id,
            fields,
        });
    };

    const people = persons.includes(transaction.cardholder)
        ? persons
        : [transaction.cardholder, ...persons];

    const ownerValue = transaction.isShared ? SHARED : transaction.cardholder;
    const ownerColor = transaction.isShared
        ? 'var(--color-shared)'
        : personColor(transaction.cardholder, people);
    const uncategorized = transaction.category === 'Uncategorized';

    const ownerOptions = [
        ...people.map((person) => ({
            value: person,
            label: person,
            color: personColor(person, people),
        })),
        {
            value: SHARED,
            label: 'Shared',
            color: 'var(--color-shared)',
        },
    ];

    const originalChanges: string[] = [];

    if (transaction.modified) {
        if (transaction.isShared !== transaction.original.isShared) {
            originalChanges.push(
                `owner was ${
                    transaction.original.isShared
                        ? 'Shared'
                        : transaction.original.cardholder
                }`
            );
        }

        if (transaction.cardholder !== transaction.original.cardholder) {
            originalChanges.push(
                `cardholder was ${transaction.original.cardholder}`
            );
        }

        if (transaction.category !== transaction.original.category) {
            originalChanges.push(
                `category was ${transaction.original.category}`
            );
        }
    }

    const originalTitle = originalChanges.join(' · ');

    return (
        <tr className="tx-row border-b border-border hover:bg-surface">
            <td className="py-2.5 pr-3 pl-5 whitespace-nowrap text-muted2">
                {transaction.date}
            </td>
            <td className="max-w-[260px] py-2.5 pr-3">
                <span className="block truncate" title={transaction.description}>
                    {transaction.description}
                </span>
                {isLoading ? (
                    <span className="text-xs text-muted">saving…</span>
                ) : isError ? (
                    <span className="text-xs text-danger">save failed</span>
                ) : transaction.modified ? (
                    <span
                        className="block truncate text-xs text-muted"
                        title={originalTitle}
                    >
                        edited
                        {originalChanges.length > 0 &&
                            ` · ${originalChanges.join(' · ')}`}
                    </span>
                ) : null}
            </td>
            <td className="py-2.5 pr-3">
                <CategoryInput
                    value={transaction.category}
                    suggestions={categories}
                    tone={uncategorized ? 'attention' : 'default'}
                    disabled={isLoading}
                    onChange={(category) => {
                        update({ category });
                    }}
                />
            </td>
            <td className="py-2.5 pr-3">
                <InlineSelect
                    label="Owner"
                    value={ownerValue}
                    options={ownerOptions}
                    color={ownerColor}
                    disabled={isLoading}
                    onChange={(owner) => {
                        if (owner === SHARED) {
                            update({ isShared: true });
                        } else {
                            update({ cardholder: owner, isShared: false });
                        }
                    }}
                />
            </td>
            <td className="py-2.5 pr-3 text-right tabular-nums">
                {formatNumber(transaction.amount)}
            </td>
            {persons.map((person) => {
                const owed = transaction.owes[person] ?? 0;

                return (
                    <td
                        key={person}
                        className="py-2.5 pr-5 text-right tabular-nums"
                        style={{
                            color:
                                owed > 0
                                    ? personColor(person, persons)
                                    : 'var(--color-muted)',
                        }}
                    >
                        {owed > 0 ? formatNumber(owed) : '–'}
                    </td>
                );
            })}
        </tr>
    );
};

export default TransactionRow;
