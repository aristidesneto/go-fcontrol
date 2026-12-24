package routers

import (
	"go-fcontrol-api/src/configs"
	"go-fcontrol-api/src/controllers"
	"go-fcontrol-api/src/middlewares"
	"go-fcontrol-api/src/services"

	"github.com/gin-gonic/gin"
)

func InitRouter(router *gin.Engine) error {
	tokens := services.NewTokenService(configs.EnvConfig.Auth.JWTSecret)

	router.GET("/", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"message": "Welcome to FControl API 2",
		})
	})

	// Transactions
	transactionController := controllers.NewTransactionController()
	expense := router.Group("/transaction", middlewares.RequireAuth(tokens))
	{
		expense.GET("", transactionController.GetTransaction)
		expense.GET("/:id", transactionController.GetTransactionByID)
		expense.POST("", transactionController.CreateTransaction)
		expense.PUT("/:id", transactionController.UpdateTransaction)
		expense.DELETE("/:id", transactionController.DeleteTransaction)
	}

	// Auth
	authController, err := controllers.NewAuthController(tokens)
	if err != nil {
		return err
	}
	auth := router.Group("/auth")
	{
		auth.POST("/login", authController.Login)
		auth.POST("/refresh", authController.Refresh)
		auth.POST("/logout", authController.Logout)
		auth.GET("/me", middlewares.RequireAuth(tokens), authController.Me)
	}

	// Users
	userController := controllers.NewUserController()
	user := router.Group("/user")
	{
		user.POST("", userController.CreateUser)
	}

	// Categories
	categoryController := controllers.NewCategoryController()
	category := router.Group("/category", middlewares.RequireAuth(tokens))
	{
		category.GET("/all", categoryController.GetCategory)
		category.POST("", categoryController.CreateCategory)
		category.PUT("/:id", categoryController.UpdateCategory)
		category.DELETE("/:id", categoryController.DeleteCategory)
	}

	// Cartões de crédito
	creditCardController := controllers.NewCreditCardController()
	creditCard := router.Group("/credit-card", middlewares.RequireAuth(tokens))
	{
		creditCard.GET("", creditCardController.GetCreditCards)
		creditCard.GET("/:id", creditCardController.GetCreditCardByID)
		creditCard.POST("", creditCardController.CreateCreditCard)
		creditCard.PUT("/:id", creditCardController.UpdateCreditCard)
		creditCard.DELETE("/:id", creditCardController.DeleteCreditCard)
	}

	return nil
}
