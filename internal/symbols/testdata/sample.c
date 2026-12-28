#include <stdio.h>
#define LIMIT 10
#define SQUARE(x) ((x) * (x))

typedef unsigned int id_t2;
typedef struct order {
    int price;
    char *name, tag[4];
    int (*callback)(int code);
} Order;

enum color { RED, GREEN = 2 };
union value { int number; };

static int counter = 0, *cursor;
extern int table[LIMIT];
int total(const Order *order, int rate);

char *label(Order *order)
{
    return order->name;
}

int total(const Order *order, int rate)
{
    int sum = order->price * rate, *ptr = &sum;
    struct order copy = *order;
    for (int i = 0; i < LIMIT; i++) { sum += i; }
    if (sum) goto done;
done:
    return sum + SQUARE(counter) + copy.price + *ptr;
}
