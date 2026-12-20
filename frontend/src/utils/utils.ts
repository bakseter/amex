import type { Transaction } from '@/api/transaction';

const nok = new Intl.NumberFormat('nb-NO', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
});

const formatNumber = (num: number) => nok.format(num);

/**
 * Each person gets a fixed colour, assigned by their position in the cardholder
 * list rather than by name, so the palette holds if the names ever change.
 */
const PERSON_COLORS = [
    'var(--color-accent)',
    'var(--color-person-2)',
    'var(--color-person-3)',
    'var(--color-person-4)',
];

const personColor = (name: string, people: string[]) => {
    const index = people.indexOf(name);

    if (index === -1) {
        return 'var(--color-muted)';
    }

    return PERSON_COLORS[index % PERSON_COLORS.length];
};

/** Statement dates arrive as dd.mm.yy. */
const parseStatementDate = (date: string) => {
    const [day, month, year] = date.split('.').map(Number);

    if (
        day === undefined ||
        month === undefined ||
        year === undefined ||
        !Number.isInteger(day) ||
        !Number.isInteger(month) ||
        !Number.isInteger(year)
    ) {
        return null;
    }

    const parsed = new Date(2000 + year, month - 1, day);
    if (
        parsed.getFullYear() !== 2000 + year ||
        parsed.getMonth() !== month - 1 ||
        parsed.getDate() !== day
    ) {
        return null;
    }

    return parsed;
};

const monthLabel = (transactions: Transaction[]) => {
    const dates = transactions
        .map((transaction) => parseStatementDate(transaction.date))
        .filter((date): date is Date => date !== null)
        .sort((a, b) => a.getTime() - b.getTime());

    const first = dates[0];
    const last = dates.at(-1);

    if (!first || !last) {
        return '';
    }

    const format = (date: Date) =>
        new Intl.DateTimeFormat('en-GB', {
            month: 'short',
            year: 'numeric',
        }).format(date);

    return format(first) === format(last)
        ? format(first)
        : `${format(first)} – ${format(last)}`;
};

export { formatNumber, monthLabel, parseStatementDate, personColor };
