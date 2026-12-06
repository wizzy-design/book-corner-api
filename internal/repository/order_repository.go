package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/wizzy-design/book-corner-api/internal/models"
)

var (
	ErrBookNotFound = errors.New("book not found")
	ErrBookNotPublished = errors.New("book is not available for purchase")
	ErrInsufficientStock = errors.New("insufficient stock")
	ErrOrderNotFound = errors.New("Order not found")
)

func CreateOrder(pool *pgxpool.Pool, req models.CreateOrderRequest) (models.Order, error){
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel();

	tx, err := pool.Begin(ctx)
	if err != nil {
		return models.Order{}, err
	}
	defer tx.Rollback(ctx)

	/* 
		FOR UPDATE locks that specific book row in Postgres. If two customers try to buy the
		last copy at the same millisecond, the second customer's transaction waits until the first transaction finishes. This physically guarantees no negative stock!
	*/
	query := `
		SELECT title, price, stock, status
		FROM books WHERE id = $1 FOR UPDATE 
	`

	var total int
	var orderItems []models.OrderItem

	// verify books, deducted stock, calc server total
	for _, item := range req.Items {
		var title, status string
		var price, stock int

		err = tx.QueryRow(ctx, query, item.BookID).Scan(
			&title,
			&price,
			&stock,
			&status,
		)
		if errors.Is(err, pgx.ErrNoRows){
			return models.Order{}, fmt.Errorf("%w: book id %d", ErrBookNotFound, item.BookID)
		}
		if err != nil {
			return models.Order{}, err
		}

		// Can only buy published books
		if status != "published" {
			return models.Order{}, fmt.Errorf("%w: '%s'", ErrBookNotPublished, title)
		}

		// Can only buy books in stock
		if item.Quantity > stock {
			return models.Order{}, fmt.Errorf("%w: '%s' (only %d left)", ErrInsufficientStock, title, stock)
		}

		// Deduct stock from the books table
		updateStockQuery := `
			UPDATE books
			SET stock = stock - $1, updated_at = CURRENT_TIMESTAMP
			WHERE id = $2
		`

		_, err = tx.Exec(ctx, updateStockQuery, item.Quantity, item.BookID)
		if err != nil {
			return models.Order{}, fmt.Errorf("failed to update stock: %w", err) 
		}

		// Accumulate total on server
		total += price * item.Quantity

		// Stash the item data for inserting into order_items
		orderItems = append(orderItems, models.OrderItem{
			BookID: item.BookID,
			BookTitle: title,
			Quantity: item.Quantity,
			UnitPrice: price,
		})
	}

	insertOrderQuery := `
		INSERT INTO orders (
			customer_name, phone, email, address, note, status, payment_status, payment_method, total
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`

	var created models.Order

	created = models.Order{
		CustomerName:  req.CustomerName,
		Phone:         req.Phone,
		Email:         req.Email,
		Address:       req.Address,
		Note:          req.Note,
		Status:        models.OrderStatusPending,
		PaymentStatus: models.PaymentStatusPending,
		PaymentMethod: req.PaymentMethod,
		Total:         total,
	}

	err = tx.QueryRow(ctx, insertOrderQuery, 
		created.CustomerName,
		created.Phone,
		created.Email,
		created.Address,
		created.Note,
		created.Status,
		created.PaymentStatus,
		created.PaymentMethod,
		created.Total,
	).Scan(&created.ID, &created.CreatedAt)

	if err != nil {
		return models.Order{}, fmt.Errorf("failed to create order: %w", err)
	}

	insertItemQuery := `
		INSERT INTO order_items (order_id, book_id, quantity, unit_price)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`

	for i := range orderItems {
		orderItems[i].OrderID = created.ID
		err = tx.QueryRow(ctx, insertItemQuery, 
			created.ID,
			orderItems[i].BookID,
			orderItems[i].Quantity,
			orderItems[i].UnitPrice,
		).Scan(&orderItems[i].ID)

		if err != nil {
			return models.Order{}, fmt.Errorf("failed to insert order item: %w", err)
		}
	}

	created.Items = orderItems

	if err = tx.Commit(ctx); err != nil {
		return models.Order{}, fmt.Errorf("failed to commit order transaction: %w", err)
	}

	return created, nil
}

func SetOrderPaymentReference(pool *pgxpool.Pool, orderID int, reference string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	query := `
		UPDATE orders
		SET payment_reference = $1
		WHERE id = $2
	`

	_, err := pool.Exec(ctx, query, reference, orderID)
	return err
}

func MarkOrderPaidByReference(pool *pgxpool.Pool, reference string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	query := `
		UPDATE orders
		SET payment_status = $1, status = $2
		WHERE payment_reference = $3
	`

	cmdTag, err := pool.Exec(ctx, query, models.PaymentStatusPaid, models.OrderStatusConfirmed, reference)
	if err != nil {
		return err
	}

	// If no row matched the payment reference, let the caller know
	if cmdTag.RowsAffected() == 0 {
		return ErrOrderNotFound
	}

	return nil
}

func GetOrderByReference(pool *pgxpool.Pool, reference string) (models.Order, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	query := `
		SELECT id, customer_name, phone, email, address, note, status, payment_status, payment_method, payment_reference, total, created_at
		FROM orders
		WHERE payment_reference = $1
	`

	var order models.Order
	err := pool.QueryRow(ctx, query, reference).Scan(
		&order.ID,
		&order.CustomerName,
		&order.Phone,
		&order.Email,
		&order.Address,
		&order.Note,
		&order.Status,
		&order.PaymentStatus,
		&order.PaymentMethod,
		&order.PaymentReference,
		&order.Total,
		&order.CreatedAt,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return models.Order{}, ErrOrderNotFound
	}
	if err != nil {
		return models.Order{}, err
	}

	return order, nil
}

func GetOrderByID(pool *pgxpool.Pool, orderID int) (models.Order, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	query := `
		SELECT id, customer_name, phone, email, address, note, status, payment_status, payment_method, payment_reference, total, created_at
		FROM orders
		WHERE id = $1
	`

	var order models.Order
	err := pool.QueryRow(ctx, query, orderID).Scan(
		&order.ID,
		&order.CustomerName,
		&order.Phone,
		&order.Email,
		&order.Address,
		&order.Note,
		&order.Status,
		&order.PaymentStatus,
		&order.PaymentMethod,
		&order.PaymentReference,
		&order.Total,
		&order.CreatedAt,
	)

	if errors.Is(err, pgx.ErrNoRows){
		return models.Order{}, ErrOrderNotFound
	}
	if err != nil {
		return models.Order{}, err
	}

	itemsQuery := `
		SELECT oi.id, oi.order_id, oi.book_id, COALESCE(b.title, '') AS book_title, oi.quantity, oi.unit_price
		FROM order_items oi
		LEFT JOIN books b ON b.id = oi.book_id
		WHERE oi.order_id = $1
		ORDER BY oi.id ASC
	`

	rows, err := pool.Query(ctx, itemsQuery, orderID)
	if err != nil {
		return models.Order{}, err
	}
	defer rows.Close()

	items := []models.OrderItem{}
	for rows.Next() {
		var item models.OrderItem
		if err := rows.Scan(
			&item.ID,
			&item.OrderID,
			&item.BookID,
			&item.BookTitle,
			&item.Quantity,
			&item.UnitPrice,
		); err != nil {
			return models.Order{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return models.Order{}, err
	}

	order.Items = items

	return order, nil
}

func GetOrders(pool *pgxpool.Pool, status string, page, limit int) ([]models.Order, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	offset := (page - 1) * limit

	// Count total matching orders
	countQuery := `
		SELECT COUNT(*)
		FROM orders
		WHERE ($1 = '' OR status = $1)
	`

	var total int
	if err := pool.QueryRow(ctx, countQuery, status).Scan(&total);
	err != nil {
		return nil, 0, err
	}

	query := `
		SELECT id, customer_name, phone, email, address, note, status, payment_status, payment_method, payment_reference, total, created_at
		FROM orders
		WHERE ($1 = '' OR status = $1)
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := pool.Query(ctx, query, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	orders := []models.Order{}
	for rows.Next() {
		var o models.Order
		err := rows.Scan(
			&o.ID,
			&o.CustomerName,
			&o.Phone,
			&o.Email,
			&o.Address,
			&o.Note,
			&o.Status,
			&o.PaymentStatus,
			&o.PaymentMethod,
			&o.PaymentReference,
			&o.Total,
			&o.CreatedAt,
		)
		if err != nil {
			return nil, 0, err
		}
		orders = append(orders, o)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return orders, total, nil
}

func UpdateOrderStatus(pool *pgxpool.Pool, orderID int, status string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var currentStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrOrderNotFound
	}
	if err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `UPDATE orders SET status = $1 WHERE id = $2`, status, orderID); err != nil {
		return err
	}

	// Restore stock once when transitioning into cancelled
	if status == models.OrderStatusCancelled && currentStatus != models.OrderStatusCancelled {
		restoreQuery := `
			UPDATE books b
			SET stock = b.stock + oi.quantity
			FROM order_items oi
			WHERE oi.order_id = $1 AND b.id = oi.book_id
		`
		if _, err := tx.Exec(ctx, restoreQuery, orderID); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}