package shop;

import java.util.List;
import static shop.Rates.TAX;

@Service
public class Sample<T> extends Base implements Runnable {
    public static final int LIMIT = 10;
    private int price, count;

    public Sample(int price) {
        this.price = price;
    }

    @Override
    public int total(int rate, String... names) throws IOException {
        int sum = price * rate + LIMIT;
        for (String name : names) { sum += name.length(); }
        Runnable task = () -> run();
        java.util.function.IntUnaryOperator op = x -> x + 1;
        try { helper(sum); } catch (IOException err) { throw err; }
        return Sample.this.count;
    }

    enum Color { RED, GREEN; }

    interface Finder { List<String> find(String key); }

    record Point(int x, int y) {}

    @interface Service { String value() default ""; }
}
